package client

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/bry-guy/ghossh/internal/predict"
	"github.com/bry-guy/ghossh/internal/server"
	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/leh"
)

type checkStep struct{ name, keys string }

var checkSteps = []checkStep{
	{"a letter", "h"}, {"more letters", "ello"}, {"a space", " "}, {"letters in one read", "wrld"},
	{"Left", "\x1b[D"}, {"Left twice", "\x1b[D\x1b[D"}, {"insert in the middle", "o"},
	{"Right", "\x1b[C"}, {"Backspace", "\x7f"}, {"insert", "r"}, {"Right to the end", "\x1b[C\x1b[C"},
	{"punctuation", ".,!"}, {"a wide character", "日"}, {"Backspace over it", "\x7f"}, {"an accent", "é"},
	{"Backspace four times", "\x7f\x7f\x7f\x7f"},
}

// Check types into a program and compares what its hints say each key will do
// with what it then draws. first is typed before, to reach a text field.
func Check(out io.Writer, argv []string, first string) error {
	const cols, rows = 80, 24
	const quiet = 300 * time.Millisecond
	var (
		mu     sync.Mutex
		tty    io.ReadWriteCloser
		last   = time.Now()
		mark   uint64
		sent   uint64
		began  bool // the program has drawn something
		asked  bool
		early  bool
		parse  error
		lastly *leh.Hint
	)
	var over *overlay
	give := func(b []byte) { // the lock is held
		over.engine.Input(b)
		sent += uint64(len(b))
		last = time.Now()
		_, _ = tty.Write(b)
	}
	screen, err := vt.NewReplying(cols, rows, func(b []byte) { give(b) })
	if err != nil {
		return err
	}
	defer screen.Close()
	over = newOverlay(screen)
	cmd := exec.Command(argv[0], argv[1:]...)
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err != nil {
		return err
	}
	tty = f
	done := make(chan struct{})
	defer func() { // before the screen goes
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		f.Close()
		<-done
	}()

	go func() {
		defer close(done)
		var split server.Splitter
		b := make([]byte, 64<<10)
		for {
			n, err := f.Read(b)
			mu.Lock()
			last, began = time.Now(), true
			split.Split(b[:n], func(b []byte) { screen.Write(b) }, func(body string) {
				kind, h, err := leh.Parse(body)
				switch {
				case err != nil:
					parse = fmt.Errorf("%q: %w", body, err)
				case kind == leh.KindAsk:
					asked = true
					give([]byte(leh.Reply))
					mark = sent
				case kind == leh.KindOff:
					lastly = nil
					over.off()
					over.engine.Off()
				case !asked:
					early = true
				default:
					if h.HasN {
						h.N += mark
					}
					lastly = &h
					over.hint(h, sent, sent)
				}
			})
			over.settle()
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	settle := func(d time.Duration) {
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			mu.Lock()
			idle := time.Since(last) > d
			mu.Unlock()
			if idle {
				return
			}
		}
	}
	// Some programs take a while to say anything.
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		started := began
		mu.Unlock()
		if started {
			break
		}
	}
	settle(2 * time.Second)
	if first != "" {
		mu.Lock()
		give([]byte(first))
		mu.Unlock()
		settle(time.Second)
	}
	mu.Lock()
	switch {
	case early:
		err = errors.New("sent a hint before the reply to its question")
	case !asked:
		err = errors.New("never asked for support")
	case parse != nil:
		err = parse
	case lastly == nil:
		err = errors.New("no hint with the cursor in a text field; use -first to get to one")
	}
	mu.Unlock()
	if err != nil {
		return err
	}

	bad := 0
	for _, s := range checkSteps {
		mu.Lock()
		live := over.engine.Live()
		over.engine.Input([]byte(s.keys))
		want, _ := over.engine.View()
		sent += uint64(len(s.keys))
		last = time.Now()
		_, _ = f.Write([]byte(s.keys))
		mu.Unlock()
		settle(quiet)
		mu.Lock()
		got := over.engine.Base()
		problem := ""
		switch {
		case parse != nil:
			problem = parse.Error()
		case lastly == nil || !over.engine.Live():
			problem = "no hint after it, or the cursor is not at the hint"
		case lastly.HasN && lastly.N < sent:
			problem = fmt.Sprintf("n is %d bytes short", sent-lastly.N)
		case lastly.HasN && lastly.N > sent:
			problem = fmt.Sprintf("n counts %d bytes that were not sent", lastly.N-sent)
		case !live:
			problem = "no hint before it"
		case !want.SameText(got):
			problem = fmt.Sprintf("the hint says %s, the program drew %s", show(want), show(got))
		}
		mu.Unlock()
		if problem == "" {
			fmt.Fprintf(out, "ok    %s\n", s.name)
			continue
		}
		bad++
		fmt.Fprintf(out, "FAIL  %s: %s\n", s.name, problem)
	}
	if bad > 0 {
		return fmt.Errorf("%d of %d failed", bad, len(checkSteps))
	}
	return nil
}

func show(f predict.Field) string {
	var b strings.Builder
	for _, g := range f.Left {
		b.WriteString(g.Text)
	}
	b.WriteByte('|')
	for _, g := range f.Right {
		b.WriteString(g.Text)
	}
	return fmt.Sprintf("%q", b.String())
}
