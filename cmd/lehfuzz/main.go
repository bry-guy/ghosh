// Command lehfuzz types random keys into a program over a slow link and
// checks every row the user is shown. Each must be one that the program drew
// itself, in that session or when given the same keys slowly.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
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

const rows = 24

var cols = 80

type key struct {
	s   string
	gap time.Duration
}

type row struct {
	y    int
	text string
}

// wrong is a row that the program never drew.
type wrong struct {
	row
	from, to time.Time
	key      int // keys sent when it was first shown
}

// run is one session.
type run struct {
	mu     sync.Mutex
	drew   map[row]time.Time // by the program, and when first
	shown  []wrong           // every row shown to the user, in order
	now    [rows]int         // index in shown of what is on each row
	sent   int
	screen *vt.Screen
	last   time.Time
	final  string
	theirs string
}

func (r *run) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.screen.Write(p)
	r.last = time.Now()
	if r.screen.Held() {
		return len(p), nil
	}
	for y, t := range strings.Split(strings.TrimSuffix(r.screen.Text(), "\n"), "\n") {
		if i := r.now[y]; i >= 0 {
			if r.shown[i].text == t {
				continue
			}
			r.shown[i].to = r.last
		}
		r.now[y] = len(r.shown)
		r.shown = append(r.shown, wrong{row: row{y, t}, from: r.last, key: r.sent})
	}
	return len(p), nil
}

func (r *run) quiet(d, limit time.Duration) {
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		r.mu.Lock()
		idle := !r.last.IsZero() && time.Since(r.last) > d
		r.mu.Unlock()
		if idle {
			return
		}
	}
}

// tap reads the client's side of the connection and notes what the program
// drew.
type tap struct {
	net.Conn
	to *io.PipeWriter
}

func (t tap) Read(b []byte) (int, error) {
	n, err := t.Conn.Read(b)
	if n > 0 {
		_, _ = t.to.Write(b[:n])
	}
	return n, err
}

func (r *run) watch(from io.Reader) {
	s, err := vt.New(cols, rows)
	check(err)
	for {
		t, b, err := wire.Read(from)
		if err != nil {
			return
		}
		if t&^wire.More != wire.Output {
			continue
		}
		_, _, out, _ := wire.Event(b)
		s.Write(out)
		r.mu.Lock()
		for y, t := range strings.Split(strings.TrimSuffix(s.Text(), "\n"), "\n") {
			if r.drew[row{y, t}].IsZero() {
				r.drew[row{y, t}] = time.Now()
			}
		}
		r.mu.Unlock()
	}
}

func play(argv []string, link lag.Link, setup string, keys []key, slow, plain bool) *run {
	r := &run{drew: map[row]time.Time{}}
	for y := range r.now {
		r.now[y] = -1
	}
	in, typed := io.Pipe()
	replies := make(chan []byte, 1024)
	go func() {
		for b := range replies {
			_, _ = typed.Write(b)
		}
	}()
	var err error
	r.screen, err = vt.NewReplying(cols, rows, func(b []byte) { replies <- slices.Clone(b) })
	check(err)
	var session *server.Session
	go func() {
		_, _ = client.Run(client.Config{
			In: in, Out: r, Size: client.Size{Cols: cols, Rows: rows}, Cmd: argv, NoPredict: plain,
			Dial: func() (io.ReadWriteCloser, error) {
				near, far := link.Pipe()
				go func() {
					_, b, err := wire.Read(far)
					check(err)
					var h wire.HelloMsg
					check(json.Unmarshal(b, &h))
					s, err := server.Start("fuzz", h.Cmd, h.Env, h.Cols, h.Rows)
					check(err)
					session = s
					_ = s.Serve(far, h)
				}()
				pr, pw := io.Pipe()
				go r.watch(pr)
				return tap{near, pw}, nil
			},
		})
	}()
	r.quiet(2*time.Second, 40*time.Second)
	if setup != "" {
		replies <- []byte(setup)
		time.Sleep(link.RTT + time.Second)
		r.quiet(500*time.Millisecond, 10*time.Second)
	}
	for _, k := range keys {
		r.mu.Lock()
		r.sent++
		r.mu.Unlock()
		replies <- []byte(k.s)
		if slow {
			time.Sleep(60 * time.Millisecond)
			r.quiet(30*time.Millisecond, time.Second)
		} else {
			time.Sleep(k.gap)
		}
	}
	time.Sleep(link.RTT*2 + 1500*time.Millisecond)
	r.quiet(700*time.Millisecond+link.RTT, 8*time.Second)
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		r.theirs = session.ScreenText()
		r.mu.Lock()
		r.final = r.screen.Text()
		r.mu.Unlock()
		if r.final == r.theirs || time.Now().After(end) {
			break
		}
	}
	session.Hangup()
	return r
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "lehfuzz:", err)
		os.Exit(1)
	}
}

const (
	left, right = "\x1b[D", "\x1b[C"
	up, down    = "\x1b[A", "\x1b[B"
	home, end   = "\x1b[H", "\x1b[F"
	del, back   = "\x1b[3~", "\x7f"
)

func pick(r *rand.Rand, s ...string) string { return s[r.IntN(len(s))] }

// word is text as people type it, with the characters that programs treat
// specially, and repeats, which are hard to tell apart.
func word(r *rand.Rand) (out []string) {
	switch r.IntN(12) {
	case 0:
		return []string{pick(r, "日", "é", "ß", "한", "🙂", "Ω")}
	case 1:
		return []string{pick(r, "(", ")", "[", "]", "{", "}", "\"", "'", "`", "#", ":", ";", "/", "@", "!", "?", "*", "-", "<", "&", "|", "\\")}
	case 2:
		c := string(rune('a' + r.IntN(26)))
		return slices.Repeat([]string{c}, 2+r.IntN(5))
	}
	for range 1 + r.IntN(7) {
		out = append(out, string(rune('a'+r.IntN(26))))
	}
	return append(out, " ")
}

func editing(r *rand.Rand) []string {
	n := 1 + r.IntN(4)
	switch r.IntN(8) {
	case 0, 1:
		return slices.Repeat([]string{back}, n)
	case 2, 3:
		return slices.Repeat([]string{left}, n)
	case 4:
		return slices.Repeat([]string{right}, n)
	case 5:
		return slices.Repeat([]string{del}, n)
	case 6:
		return []string{home}
	default:
		return []string{end}
	}
}

func generate(mode string, r *rand.Rand, n int) (keys []key) {
	var s []string
	insert := func() {
		for range 1 + r.IntN(5) {
			switch r.IntN(10) {
			case 0, 1, 2:
				s = append(s, editing(r)...)
			case 3:
				s = append(s, pick(r, "\r", "\t", "\x17", "\x15", "\x14", up, down, "\x0f0", "\x1b[200~pasted\x1b[201~", "\x1b[1;5D"))
			default:
				s = append(s, word(r)...)
			}
		}
	}
	for len(s) < n {
		switch mode {
		case "vim":
			switch r.IntN(3) {
			case 0:
				s = append(s, strings.Split(pick(r, "dd", "dd", "x", "p", "P", "u", "J", "j", "k", "w", "b", "0", "$", "D", "yyp", ".", "3x", "2dd", "dw", ">>", "~", "gg", "G", "rZ", "zz"), "")...)
			case 1:
				s = append(s, strings.Split(pick(r, "i", "a", "A", "I", "o", "O", "cw", "cc", "S", "C", "s", "R"), "")...)
				insert()
				s = append(s, "\x1b")
			default:
				s = append(s, "\x1b", "d", "d", "o")
				insert()
				s = append(s, "\x1b")
			}
		case "simple": // only what a hint can describe
			if r.IntN(3) == 0 {
				s = append(s, editing(r)...)
			} else {
				s = append(s, word(r)...)
			}
		case "readline", "agent":
			switch r.IntN(12) {
			case 0, 1, 2:
				s = append(s, editing(r)...)
			case 3:
				s = append(s, pick(r, "\x01", "\x05", "\x17", "\x15", "\x0b", "\x19", "\x14", "\x1bb", "\x1bf", "\x1bd", "\x02", "\x06", "\x1b[1;5D", "\x1b[200~pasted\x1b[201~"))
			case 4:
				if mode == "readline" {
					s = append(s, pick(r, "\r", up, down, "\x03", "\x12"))
				} else {
					s = append(s, pick(r, "\x1b\r", "\x0a", up, down))
				}
			default:
				s = append(s, word(r)...)
			}
		}
	}
	for i, c := range s {
		gap := time.Duration(30+r.IntN(130)) * time.Millisecond
		if r.IntN(6) == 0 {
			gap = time.Duration(r.IntN(5)) * time.Millisecond // two at once
		}
		if c == "\x1b" || i+1 < len(s) && s[i+1] == "\x1b" {
			gap = 90 * time.Millisecond
		}
		keys = append(keys, key{c, gap})
	}
	return keys
}

// between reports whether a row is a step that the program went past without
// drawing it, as a busy one does. That is so if the last few keys lead to it
// from a row that the program drew before, and the next few lead from it to one
// that it drew after. Only keys that change text next to the caret count.
func (r *run) between(w wrong, keys []key) bool {
	text := func(row string) string { return strings.TrimRight(row, " │▎") } // less a border
	// leads reports whether keys typed at some place in one row give another.
	leads := func(from, to string, typed []key) bool {
		a, b := []rune(from), []rune(to)
		for i := 0; i <= len(a); i++ {
			left, right, ok := slices.Clone(a[:i]), a[i:], true
			for _, k := range typed {
				switch {
				case k.s == "\x7f" && len(left) > 0:
					left = left[:len(left)-1]
				case k.s == "\x1b[3~":
					right = right[min(1, len(right)):]
				case k.s >= " " && k.s != "\x7f":
					left = append(left, []rune(k.s)...)
				default:
					ok = false
				}
			}
			if ok && text(string(left)+string(right)) == text(string(b)) {
				return true
			}
		}
		return false
	}
	// The count of keys may be one ahead of the row.
	for at := w.key; at >= max(0, w.key-1); at-- {
		var from, to bool
		for d, when := range r.drew {
			if d.y != w.y {
				continue
			}
			for n := 1; n <= 16; n++ {
				from = from || when.Before(w.from) && at >= n && leads(d.text, w.text, keys[at-n:at])
				to = to || when.After(w.from) && at+n <= len(keys) && leads(w.text, d.text, keys[at:at+n])
			}
		}
		if from && to {
			return true
		}
	}
	return false
}

func main() {
	var link lag.Link
	seed := flag.Uint64("seed", 1, "")
	seeds := flag.Int("seeds", 1, "how many, from -seed on")
	n := flag.Int("n", 120, "keys, about")
	mode := flag.String("mode", "simple", "simple, readline, agent or vim")
	setup := flag.String("setup", "", "keys to send first")
	keysOnly := flag.String("keys", "", "Go-quoted keys to type in place of random ones, separated by spaces")
	plain := flag.Bool("no-predict", false, "to test this test")
	most := flag.Int("show", 6, "wrong rows to print for each seed")
	flag.IntVar(&cols, "cols", 80, "width; a narrow one tests wrapping")
	flag.DurationVar(&link.RTT, "rtt", 150*time.Millisecond, "round trip")
	flag.DurationVar(&link.Jitter, "jitter", 0, "")
	flag.Float64Var(&link.Loss, "loss", 0, "")
	flag.Parse()

	bad := 0
	for s := *seed; s < *seed+uint64(*seeds); s++ {
		keys := generate(*mode, rand.New(rand.NewPCG(s, 7)), *n)
		if *keysOnly != "" {
			keys = nil
			for _, k := range strings.Fields(*keysOnly) {
				var c string
				check(json.Unmarshal([]byte(`"`+k+`"`), &c))
				keys = append(keys, key{c, 90 * time.Millisecond})
			}
		}
		var ref, got *run
		var wg sync.WaitGroup
		wg.Go(func() { ref = play(flag.Args(), lag.Link{}, *setup, keys, true, true) })
		wg.Go(func() { got = play(flag.Args(), link, *setup, keys, false, *plain) })
		wg.Wait()

		inRef := map[string]bool{} // on any row: a menu above may differ
		for d := range ref.drew {
			inRef[d.text] = true
		}
		var wrongs []wrong
		var total time.Duration
		skipped := 0
		early := 0 // shown before the program's own came
		for _, w := range got.shown {
			at, drawn := got.drew[w.row]
			if !drawn || at.Sub(w.from) > 5*time.Millisecond {
				early++
			}
			if drawn || inRef[w.text] {
				continue
			}
			if got.between(w, keys) {
				skipped++
				continue
			}
			if w.to.IsZero() {
				w.to = got.last.Add(time.Hour)
			}
			total += w.to.Sub(w.from)
			wrongs = append(wrongs, w)
		}
		ends := got.final == got.theirs
		fmt.Printf("seed %d: %d keys, %d rows shown, %d predicted, %d skipped, %d wrong for %d ms, ends right %v\n", s, len(keys), len(got.shown), early, skipped, len(wrongs), total.Milliseconds(), ends)
		if ref.final != got.final {
			// Not a fault by itself: Emacs drops what is typed ahead when a
			// command fails, and Esc followed closely by a letter is Alt.
			fmt.Println("  typed slowly, it ends in another state, so some rows may be right after all")
		}
		if !ends {
			fmt.Printf("--- user\n%s--- program\n%s", got.final, got.theirs)
		}
		if early == 0 && !*plain {
			fmt.Println("  nothing was predicted: did the program start, and send hints?")
		}
		if len(wrongs) > 0 || !ends || early == 0 && !*plain {
			bad++
		}
		for i, w := range wrongs {
			if i == *most {
				break
			}
			var before []string
			for _, k := range keys[max(0, w.key-14):w.key] {
				before = append(before, k.s)
			}
			fmt.Printf("  key %d, row %d, %4d ms: %q  after %q\n", w.key, w.y, w.to.Sub(w.from).Milliseconds(), w.text, before)
			// What the program had on that row about then.
			var near []string
			for d, at := range got.drew {
				if d.y == w.y && at.After(w.from.Add(-link.RTT)) && at.Before(w.from.Add(2*link.RTT)) {
					near = append(near, fmt.Sprintf("%+5d ms %q", at.Sub(w.from).Milliseconds(), d.text))
				}
			}
			slices.Sort(near)
			for _, n := range near {
				fmt.Println("        drawn", n)
			}
		}
	}
	if bad > 0 {
		fmt.Printf("%d of %d seeds showed something wrong\n", bad, *seeds)
		os.Exit(1)
	}
}
