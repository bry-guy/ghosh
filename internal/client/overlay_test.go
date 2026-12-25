package client

import (
	"strings"
	"testing"

	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/leh"
)

// hinted is an overlay on a screen that shows "> ab" with a hint at the end.
func hinted(t *testing.T, body string) *overlay {
	t.Helper()
	s, err := vt.New(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	o := newOverlay(s)
	s.Write([]byte("> ab"))
	_, h, err := leh.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	o.hint(h, 0, 0)
	o.settle()
	return o
}

func typed(o *overlay, keys string) string {
	o.engine.Input([]byte(keys))
	return string(o.draw(nil))
}

func TestDrawsAtTheCaret(t *testing.T) {
	if got := typed(hinted(t, "n=0:b=2:w=30"), "Q"); !strings.Contains(got, "Q") {
		t.Errorf("not drawn: %q", got)
	}
}

// A password prompt on another row, from a program that sends no hints.
func TestSilentWhenTheCursorLeft(t *testing.T) {
	for _, body := range []string{"n=0:b=2:w=30", "b=2:w=30", "b=2:w=30:c=r"} {
		o := hinted(t, body)
		o.screen.Write([]byte("\r\nPassword: "))
		o.settle()
		if got := typed(o, "Q"); strings.Contains(got, "Q") {
			t.Errorf("%s: drawn: %q", body, got)
		}
	}
}

func TestBackWhenTheCursorIs(t *testing.T) {
	o := hinted(t, "n=0:b=2:w=30")
	o.screen.Write([]byte("\x1b7\r\nspinner\x1b8"))
	o.settle()
	if got := typed(o, "Q"); !strings.Contains(got, "Q") {
		t.Errorf("not drawn: %q", got)
	}
}

// A key that the program ignores: no frame comes for it.
func TestIgnoredKey(t *testing.T) {
	o := hinted(t, "b=2:w=30")
	if got := typed(o, "?"); !strings.Contains(got, "?") {
		t.Fatalf("not drawn: %q", got)
	}
	o.erase(nil)
	o.handled(1)
	if got := typed(o, "Q"); strings.Contains(got, "?") || !strings.Contains(got, "Q") {
		t.Errorf("after it was handled: %q", got)
	}
}

// A placeholder stays until there is text.
func TestPlaceholder(t *testing.T) {
	o := hinted(t, "b=0:w=30")
	o.screen.Write([]byte("Ask anything\x1b[5G"))
	o.settle()
	o.hint(leh.Hint{Room: 30, Ops: leh.DefaultOps | leh.Ends}, 0, 0)
	o.settle()
	if got := typed(o, "\x1b[F"); got != "" {
		t.Errorf("End drew %q", got)
	}
	if got := typed(o, "x"); !strings.Contains(got, "x") {
		t.Errorf("x drew %q", got)
	}
	o.erase(nil)
	if got := typed(o, "\x7f"); got != "" {
		t.Errorf("x, Backspace drew %q", got)
	}
}
