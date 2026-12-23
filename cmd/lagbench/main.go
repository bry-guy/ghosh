// Command lagbench types into a program through ghosh's client over a
// simulated link and measures when each character shows on the user's screen.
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

	"github.com/bry-guy/ghosh/internal/client"
	"github.com/bry-guy/ghosh/internal/lag"
	"github.com/bry-guy/ghosh/internal/server"
	"github.com/bry-guy/ghosh/internal/vt"
	"github.com/bry-guy/ghosh/internal/wire"
)

// Result is one run, in milliseconds.
type Result struct {
	App       string    `json:"app"`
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
		text    = flag.String("text", "the quick brown fox jumps over the lazy dog", "what to type")
		setup   = flag.String("setup", "", `keys to send first, e.g. "i"`)
		gap     = flag.Duration("gap", 90*time.Millisecond, "average time between keys")
		ready   = flag.Duration("ready", 2*time.Second, "how long the program must be quiet before typing")
		asJSON  = flag.Bool("json", false, "print JSON")
		dump    = flag.Bool("dump", false, "print the user's screen at the end")
		cols    = flag.Int("cols", 100, "")
		rows    = flag.Int("rows", 30, "")
		session *server.Session
	)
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

	u.quiet(*ready, 30*time.Second)
	if *setup != "" {
		send(*setup)
		time.Sleep(link.RTT)
		u.quiet(500*time.Millisecond+link.RTT, 10*time.Second)
	}

	n := len(*text)
	sent, shown := make([]time.Time, n+1), make([]time.Time, n+1)
	best, takenBack := 0, 0
	u.mu.Lock()
	u.watch = func(screen string, at time.Time) {
		now := 0
		for k := n; k > 0; k-- {
			if strings.Contains(screen, strings.TrimRight((*text)[:k], " ")) {
				now = k
				break
			}
		}
		if now < best {
			takenBack++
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
		send((*text)[k-1 : k])
		time.Sleep(*gap/2 + rand.N(*gap))
	}
	time.Sleep(link.RTT*2 + time.Second)
	u.quiet(500*time.Millisecond, 5*time.Second)

	u.mu.Lock()
	defer u.mu.Unlock()
	r := Result{App: *app, Predict: !*plain, RTT: ms(link.RTT), Loss: link.Loss, Keys: n, TakenBack: takenBack}
	for k := 1; k <= n; k++ {
		if (*text)[k-1] == ' ' || shown[k].IsZero() {
			continue // a space alone can't be seen
		}
		r.Latencies = append(r.Latencies, ms(shown[k].Sub(sent[k])))
	}
	r.Keys -= strings.Count(*text, " ")
	r.Shown = len(r.Latencies)
	if s := slices.Sorted(slices.Values(r.Latencies)); len(s) > 0 {
		r.P50, r.P95, r.Max = s[len(s)/2], s[len(s)*95/100], s[len(s)-1]
		fast := 0
		for _, l := range s {
			if l <= 16 {
				fast++
			}
		}
		r.Instant = float64(fast) / float64(r.Keys)
	}
	r.EndsRight = session.ScreenText() == u.screen.Text()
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

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "lagbench:", err)
		os.Exit(1)
	}
}
