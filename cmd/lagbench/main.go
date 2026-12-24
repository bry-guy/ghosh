// Command lagbench types into a program over a simulated link and measures
// when each character shows on the user's screen: through ghossh's client in
// this process, or with -via through a real tool in a real terminal.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/bry-guy/ghossh/internal/client"
	"github.com/bry-guy/ghossh/internal/lag"
	"github.com/bry-guy/ghossh/internal/server"
	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/internal/wire"
)

// Result is one run, in milliseconds.
type Result struct {
	App       string    `json:"app"`
	Via       string    `json:"via,omitempty"`
	Predict   bool      `json:"predict"`
	RTT       float64   `json:"rtt_ms"`
	Loss      float64   `json:"loss"`
	Keys      int       `json:"keys"`
	Shown     int       `json:"shown"`
	P50       float64   `json:"p50_ms"`
	P95       float64   `json:"p95_ms"`
	Max       float64   `json:"max_ms"`
	Instant   float64   `json:"instant"`    // share shown within 16 ms
	TakenBack int       `json:"taken_back"` // times shown text went away again
	EndsRight bool      `json:"ends_right"` // the user's screen ends equal to the program's
	Latencies []float64 `json:"latencies_ms"`

	// The same for edits in the middle of the line, with -edit.
	EditKeys      int       `json:"edit_keys,omitempty"`
	EditP50       float64   `json:"edit_p50_ms"`
	EditP95       float64   `json:"edit_p95_ms"`
	EditLatencies []float64 `json:"edit_latencies_ms,omitempty"`
}

// step is a key and what the line must then say.
type step struct{ key, line string }

// script types text, and with edit goes back and replaces the word before
// the last. No two steps that change the line leave it the same.
func script(text string, edit bool) (steps []step, typed int) {
	steps = []step{{}}
	for k := range text {
		steps = append(steps, step{text[k : k+1], text[:k+1]})
	}
	typed = len(text)
	at := strings.LastIndexByte(text, ' ')
	if !edit || at < 0 {
		return steps, typed
	}
	left, right := text[:at], text[at:]
	for range right {
		steps = append(steps, step{"\x1b[D", text})
	}
	for left != "" && !strings.HasSuffix(left, " ") {
		left = left[:len(left)-1]
		steps = append(steps, step{"\x7f", left + right})
	}
	for _, c := range "wet" {
		left += string(c)
		steps = append(steps, step{string(c), left + right})
	}
	return steps, typed
}

// spread is the median, the 95th percentile and the maximum.
func spread(l []float64) (p50, p95, most float64) {
	if len(l) == 0 {
		return 0, 0, 0
	}
	s := slices.Sorted(slices.Values(l))
	return s[len(s)/2], s[len(s)*95/100], s[len(s)-1]
}

type user struct {
	mu     sync.Mutex
	screen *vt.Screen
	last   time.Time
	watch  func(text string, at time.Time)
}

func (u *user) Write(p []byte) (int, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.screen.Write(p)
	u.last = time.Now()
	if u.watch != nil && !u.screen.Held() {
		u.watch(u.screen.Text(), u.last)
	}
	return len(p), nil
}

func (u *user) quiet(d, limit time.Duration) {
	end := time.Now().Add(limit)
	for time.Now().Before(end) {
		u.mu.Lock()
		idle := !u.last.IsZero() && time.Since(u.last) > d
		u.mu.Unlock()
		if idle {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func main() {
	var (
		link    lag.Link
		app     = flag.String("app", "", "name for the results")
		plain   = flag.Bool("no-predict", false, "what plain ssh would show")
		text    = flag.String("text", "Zany foxes quickly jump over the lazy dog", "what to type; it should start with something that is not on screen yet")
		edit    = flag.Bool("edit", false, "then also edit in the middle of the line")
		setup   = flag.String("setup", "", `keys to send first, e.g. "i"`)
		gap     = flag.Duration("gap", 90*time.Millisecond, "average time between keys")
		ready   = flag.Duration("ready", 2*time.Second, "how long the program must be quiet before typing")
		asJSON  = flag.Bool("json", false, "print JSON")
		dump    = flag.Bool("dump", false, "print the user's screen at the end")
		cols    = flag.Int("cols", 100, "")
		rows    = flag.Int("rows", 30, "")
		via     = flag.String("via", "", "local, ssh, mosh, mosh-always, mosh-off, ghossh or ghossh-off; the program is then a shell script")
		host    remote
		session *server.Session
	)
	flag.StringVar(&host.sshd, "sshd", "127.0.0.1:2299", "with -via: sshd to use")
	flag.StringVar(&host.config, "ssh-config", "", "with -via: ssh config that has the host \"bench\"")
	flag.BoolVar(&host.real, "real", false, "with -via: the host is another machine")
	flag.StringVar(&host.ghossh, "ghossh", "bin/ghossh", "with -via: ghossh binary")
	flag.DurationVar(&link.RTT, "rtt", 200*time.Millisecond, "round trip")
	flag.DurationVar(&link.Jitter, "jitter", 0, "extra delay, up to this much each way")
	flag.Float64Var(&link.Loss, "loss", 0, "chance that a packet is lost")
	flag.Parse()

	in, keys := io.Pipe()
	replies := make(chan []byte, 256)
	go func() {
		for b := range replies {
			_, _ = keys.Write(b)
		}
	}()
	send := func(s string) { replies <- []byte(s) }
	screen, err := vt.NewReplying(*cols, *rows, func(b []byte) { replies <- slices.Clone(b) })
	check(err)
	u := &user{screen: screen}

	stop, started := func() {}, func() bool { return true }
	if *via != "" {
		tty, end, err := startVia(*via, link, host, strings.Join(flag.Args(), " "), *cols, *rows)
		check(err)
		stop = end
		if *via != "local" {
			started = func() bool { return !server.LineMode(tty) }
		}
		go func() { _, _ = io.Copy(tty, in) }()
		go func() { _, _ = io.Copy(u, tty) }()
	} else {
		go func() {
			_, err := client.Run(client.Config{
				In: in, Out: u, Size: client.Size{Cols: *cols, Rows: *rows}, Cmd: flag.Args(), NoPredict: *plain,
				Dial: func() (io.ReadWriteCloser, error) {
					near, far := link.Pipe()
					go func() {
						_, b, err := wire.Read(far)
						var h wire.HelloMsg
						check(err)
						check(json.Unmarshal(b, &h))
						s, err := server.Start("bench", h.Cmd, h.Env, h.Cols, h.Rows)
						check(err)
						session = s
						_ = s.Serve(far, h)
					}()
					return near, nil
				},
			})
			check(err)
		}()
	}

	u.quiet(*ready, 30*time.Second)
	if !started() { // the terminal itself would echo the keys, at once
		stop()
		fmt.Fprintf(os.Stderr, "lagbench: %s %s: it didn't start; the screen says:\n%s\n", *app, *via, strings.TrimSpace(u.screen.Text()))
		os.Exit(1)
	}
	if *setup != "" {
		send(*setup)
		time.Sleep(link.RTT + time.Second)
		u.quiet(500*time.Millisecond+link.RTT, 10*time.Second)
	}

	steps, typed := script(*text, *edit)
	n := len(steps) - 1
	sent, shown := make([]time.Time, n+1), make([]time.Time, n+1)
	best, takenBack := 0, 0
	u.mu.Lock()
	if strings.Contains(u.screen.Text(), steps[1].line) {
		fmt.Fprintf(os.Stderr, "lagbench: %s: %q is on screen before it is typed\n", *app, steps[1].line)
	}
	u.watch = func(screen string, at time.Time) {
		now := 0
		for k := count(sent); k > 0; k-- {
			if strings.Contains(screen, strings.TrimRight(steps[k].line, " ")) {
				now = k
				break
			}
		}
		if now < best {
			takenBack++
			if *dump {
				fmt.Fprintf(os.Stderr, "taken back at %d of %d sent: %q, then %q\n", best, count(sent), steps[best].line, steps[now].line)
			}
		}
		for k := 1; k <= now; k++ {
			if shown[k].IsZero() && !sent[k].IsZero() {
				shown[k] = at
			}
		}
		best = now
	}
	u.mu.Unlock()
	for k := 1; k <= n; k++ {
		u.mu.Lock()
		sent[k] = time.Now()
		u.mu.Unlock()
		send(steps[k].key)
		time.Sleep(*gap/2 + rand.N(*gap))
	}
	time.Sleep(link.RTT*2 + time.Second)
	u.quiet(500*time.Millisecond, 5*time.Second)

	defer stop()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.watch = nil
	if shown[1].IsZero() && best == 0 { // it didn't start: that is no result
		stop()
		fmt.Fprintf(os.Stderr, "lagbench: %s %s: no key was ever drawn; the screen says:\n%s\n", *app, *via, strings.TrimSpace(u.screen.Text()))
		os.Exit(1)
	}
	r := Result{App: *app, Via: *via, Predict: !*plain && *via != "local" && *via != "ssh" && !strings.HasSuffix(*via, "-off"), RTT: ms(link.RTT), Loss: link.Loss, TakenBack: takenBack}
	fast := 0
	for k := 1; k <= n; k++ {
		if strings.TrimRight(steps[k].line, " ") == strings.TrimRight(steps[k-1].line, " ") {
			continue // can't be seen in the text
		}
		if k > typed {
			r.EditKeys++
		} else {
			r.Keys++
		}
		if shown[k].IsZero() {
			continue
		}
		l := ms(shown[k].Sub(sent[k]))
		if k > typed {
			r.EditLatencies = append(r.EditLatencies, l)
			continue
		}
		r.Latencies = append(r.Latencies, l)
		if l <= 16 {
			fast++
		}
	}
	r.Shown = len(r.Latencies)
	r.Instant = float64(fast) / float64(max(r.Keys, 1))
	r.P50, r.P95, r.Max = spread(r.Latencies)
	r.EditP50, r.EditP95, _ = spread(r.EditLatencies)
	if *via != "" {
		r.EndsRight = best == n // there is no access to the program's screen
	} else {
		r.EndsRight = session.ScreenText() == u.screen.Text()
	}
	if *dump {
		x, y := u.screen.Cursor()
		fmt.Fprintf(os.Stderr, "%s\ncursor %d,%d visible %v alt %v\n", u.screen.Text(), x, y, u.screen.CursorVisible(), u.screen.Alt())
	}
	if *asJSON {
		check(json.NewEncoder(os.Stdout).Encode(r))
		return
	}
	fmt.Printf("%-10s predict=%-5v rtt=%.0fms loss=%.0f%%  p50 %.0f  p95 %.0f  max %.0f ms  instant %.0f%%  shown %d/%d  taken back %d  ends right %v\n",
		r.App, r.Predict, r.RTT, r.Loss*100, r.P50, r.P95, r.Max, r.Instant*100, r.Shown, r.Keys, r.TakenBack, r.EndsRight)
}

func count(ts []time.Time) (n int) {
	for _, t := range ts {
		if !t.IsZero() {
			n++
		}
	}
	return n
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "lagbench:", err)
		os.Exit(1)
	}
}
