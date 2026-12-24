package synth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bry-guy/ghossh/internal/vt"
)

func TestSynth(t *testing.T) {
	screen, err := vt.New(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	s := New(screen, OpenPrompts(""), func() string { return "repl" })
	now := time.Now()
	step := func(in, out string, want Verdict, n uint64, b, a int) {
		t.Helper()
		if in != "" {
			s.Input([]byte(in))
		}
		screen.Write([]byte(out))
		h, v := s.Look(now)
		if v != want || v == Hint && (h.N != n || h.Before != b || h.After != a) {
			t.Errorf("in %q out %q: %v %+v, want %v n=%d b=%d a=%d", in, out, v, h, want, n, b, a)
		}
	}
	step("", "$ ", None, 0, 0, 0)
	step("l", "l", Hint, 1, 1, 0)
	step("sx", "s", Hint, 2, 2, 0) // x is not echoed yet
	step("", "x", Hint, 3, 3, 0)
	step("\x1b[D", "\b", Hint, 6, 2, 1)
	step("y", "yx\b", Hint, 7, 3, 1)
	step("\r", "\r\nout\r\n$ ", Hint, 8, 0, 0) // the same prompt again
	step("a", "a", Hint, 9, 1, 0)
	step("\r", "\r\nPassword: ", Wrong, 0, 0, 0)
	step("s", "", None, 0, 0, 0)
	step("e", "", None, 0, 0, 0)
	step("\r", "\r\n$ ", Hint, 13, 0, 0)
	step("j", "\x1b[3;1Hmenu", Wait, 0, 0, 0)
	now = now.Add(time.Second)
	step("", "", Wrong, 0, 0, 0)
}

func TestCommandsComeFirst(t *testing.T) {
	for _, c := range []struct {
		program, prompt string
		first, later    string
	}{
		{"claude", "❯ ", commands, ""},
		{"bash", "$ ", "", ""},
	} {
		screen, err := vt.New(40, 5)
		if err != nil {
			t.Fatal(err)
		}
		defer screen.Close()
		s := New(screen, OpenPrompts(""), func() string { return c.program })
		screen.Write([]byte(c.prompt))
		if h, v := s.Look(time.Now()); v != Hint || h.Not != c.first {
			t.Errorf("%s, empty: %v %q, want %q", c.program, v, h.Not, c.first)
		}
		s.Input([]byte("a"))
		screen.Write([]byte("a"))
		if h, v := s.Look(time.Now()); v != Hint || h.Not != c.later {
			t.Errorf("%s, after a: %v %q, want %q", c.program, v, h.Not, c.later)
		}
	}
}

func TestKnownPrompts(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state", "prompts")
	first := func(program, out string) Verdict {
		screen, err := vt.New(40, 5)
		if err != nil {
			t.Fatal(err)
		}
		defer screen.Close()
		s := New(screen, OpenPrompts(file), func() string { return program })
		screen.Write([]byte(out))
		_, v := s.Look(time.Now())
		s.Input([]byte("a"))
		screen.Write([]byte("a"))
		s.Look(time.Now())
		return v
	}
	for _, c := range []struct {
		program, out string
		want         Verdict
	}{
		{"zsh", "~/dev ❯ ", Hint},
		{"bash", "Password: ", None},
		{"vim", "$ ", None},
		{"codex", "› \x1b[2mAsk anything\x1b[m\x1b[3G", Hint},
		{"codex", "› Yes, go on\x1b[3G", None},
		{"claude", "❯\u00a0\x1b[7m \x1b[m\x1b[3G", Hint},
		{"repl", ">>> ", None},
		{"repl", ">>> ", Hint}, // learned
		{"other", ">>> ", None},
	} {
		if got := first(c.program, c.out); got != c.want {
			t.Errorf("%s %q: %v, want %v", c.program, c.out, got, c.want)
		}
	}
	if b, _ := os.ReadFile(file); strings.Contains(string(b), ">") {
		t.Errorf("the file has the prompt's text: %q", b)
	}
}

func TestIgnoredEnter(t *testing.T) {
	screen, err := vt.New(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	s := New(screen, OpenPrompts(""), func() string { return "agy" })
	screen.Write([]byte("> "))
	s.Look(time.Now())
	s.Input([]byte("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[?62c\r"))
	if !s.Stopped() {
		t.Error("not stopped after Enter")
	}
	s.Look(time.Now())
	n := uint64(len("\x1b]11;rgb:0000/0000/0000\x1b\\\x1b[?62c\r"))
	if h, v := s.Look(time.Now()); v != Hint || h.N != n {
		t.Errorf("after an ignored Enter: %v %+v, want n=%d", v, h, n)
	}
	s.Input([]byte("a"))
	screen.Write([]byte("\x1b[2K\rbanner\r\n> a"))
	if _, v := s.Look(time.Now()); v != Wait {
		t.Errorf("moved: %v", v)
	}
}

// Typed text and a Left that arrive together.
func TestBurstWithLeft(t *testing.T) {
	screen, err := vt.New(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	s := New(screen, OpenPrompts(""), func() string { return "bash" })
	screen.Write([]byte("$ "))
	s.Look(time.Now())
	s.Input([]byte("dog\x1b[D"))
	screen.Write([]byte("dog\b"))
	if h, v := s.Look(time.Now()); v != Hint || h.N != 6 || h.Before != 2 || h.After != 1 {
		t.Errorf("%v %+v", v, h)
	}
}
