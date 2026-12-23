package synth

import (
	"testing"
	"time"

	"github.com/bry-guy/ghosh/internal/vt"
)

func TestSynth(t *testing.T) {
	screen, err := vt.New(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	s := New(screen)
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
