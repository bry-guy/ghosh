package predict

import (
	"testing"

	"github.com/bry-guy/ghossh/leh"
)

func field(left, right string, room int) Field {
	g := func(s string) (out []Glyph) {
		for _, r := range s {
			out = append(out, Glyph{string(r), "", runeWidth(r)})
		}
		return
	}
	l := g(left)
	return Field{l, g(right), room, width(l)}
}

func runeWidth(r rune) int {
	switch {
	case r >= 0x300 && r < 0x370:
		return 0
	case r >= 0x1100:
		return 2
	}
	return 1
}

func show(f Field) string {
	s := ""
	for _, g := range f.Left {
		s += g.Text
	}
	s += "|"
	for _, g := range f.Right {
		s += g.Text
	}
	return s
}

func engine(h leh.Hint, f Field) *Engine {
	e := &Engine{Width: runeWidth}
	e.Hint(h, "", f, 0, 0)
	return e
}

func TestView(t *testing.T) {
	all := leh.DefaultOps | leh.Delete | leh.Ends
	for _, c := range []struct {
		name, left, right, in, want string
		ops                         leh.Ops
		not                         string
	}{
		{"insert", "", "", "hi", "hi|", all, ""},
		{"insert mid", "a", "b", "xy", "axy|b", all, ""},
		{"wide", "", "", "日本", "日本|", all, ""},
		{"backspace", "abc", "", "\x7f\x7fz", "az|", all, ""},
		{"backspace past b", "a", "", "\x7f\x7fz", "|", all, ""},
		{"arrows", "abc", "", "\x1b[D\x1b[Dx\x1b[Cy", "axby|c", all, ""},
		{"app arrows", "abc", "", "\x1bOD\x1bODx", "ax|bc", all, ""},
		{"home end", "abc", "", "\x1b[Hx\x1b[Fy", "xabcy|", all, ""},
		{"delete", "a", "bc", "\x1b[3~", "a|c", all, ""},
		{"kitty", "a", "", "\x1b[98u\x1b[98;1:3u\x1b[127u\x1b[99:67;2uD", "aCD|", all, ""},
		{"numlock", "ab", "", "\x1b[1;129D", "a|b", all, ""},
		{"enter stops", "", "", "a\rb", "a|", all, ""},
		{"ctrl stops", "", "", "a\x01b", "a|", all, ""},
		{"alt stops", "", "", "a\x1bbc", "a|", all, ""},
		{"word move stops", "ab", "", "\x1b[1;5Dx", "ab|", all, ""},
		{"paste stops", "", "", "a\x1b[200~zz\x1b[201~", "a|", all, ""},
		{"excluded", "", "", "a(b", "a|", all, "(["},
		{"focus and motion", "", "", "a\x1b[I\x1b[<35;3;4Mb", "ab|", all, ""},
		{"click stops", "", "", "a\x1b[<0;3;4Mb", "a|", all, ""},
		{"reply", "", "", "a\x1b]11;rgb:0/0/0\x1b\\b", "ab|", all, ""},
		{"no insert", "ab", "", "x", "ab|", leh.Move, ""},
		{"replace", "", "abc", "xy", "xy|c", leh.Replace, ""},
		{"room", "", "", "0123456789abc", "012345678|", all, ""},
		{"combining stops", "", "", "e\u0301x", "e|", all, ""},
		{"split escape", "ab", "", "\x1b[", "ab|", all, ""},
	} {
		e := engine(leh.Hint{Room: 10, HasN: true, Ops: c.ops, Not: c.not}, field(c.left, c.right, 10))
		e.Input([]byte(c.in))
		if f, _ := e.View(); show(f) != c.want {
			t.Errorf("%s: got %q, want %q", c.name, show(f), c.want)
		}
	}
}

func TestReconcile(t *testing.T) {
	h := leh.Hint{Room: 20, HasN: true, Ops: leh.DefaultOps}
	e := engine(h, field("", "", 20))
	e.Input([]byte("hello"))
	h.N = 2
	e.Hint(h, "", field("he", "", 18), 0, 0)
	if f, changed := e.View(); show(f) != "hello|" || !changed {
		t.Errorf("got %q %v", show(f), changed)
	}
	// The program did something else with the keys: its frame wins.
	h.N = 5
	e.Hint(h, "", field("HELLO!", "", 14), 0, 0)
	if f, changed := e.View(); show(f) != "HELLO!|" || changed {
		t.Errorf("got %q %v", show(f), changed)
	}
}

func TestStopUntilHandled(t *testing.T) {
	h := leh.Hint{Room: 20, HasN: true, Ops: leh.DefaultOps}
	e := engine(h, field("a", "", 20))
	e.Input([]byte("b\rnext"))
	if f, _ := e.View(); show(f) != "ab|" {
		t.Errorf("got %q", show(f))
	}
	h.N = 2
	e.Hint(h, "", field("", "", 20), 0, 0)
	if f, _ := e.View(); show(f) != "next|" {
		t.Errorf("after enter: got %q", show(f))
	}
}

func TestNoCount(t *testing.T) {
	h := leh.Hint{Room: 20, Ops: leh.DefaultOps}
	e := engine(h, field("", "", 20))
	e.Input([]byte("aab"))
	e.Hint(h, "", field("a", "", 19), 0, 0)
	if f, _ := e.View(); show(f) != "aab|" {
		t.Errorf("got %q", show(f))
	}
	e.Hint(h, "", field("aa", "", 18), 0, 0)
	if f, _ := e.View(); show(f) != "aab|" {
		t.Errorf("got %q", show(f))
	}
	// No prediction gives this frame: only what was delivered is dropped.
	e.Input([]byte("c"))
	e.Hint(h, "", field("zz", "", 18), 3, 3)
	if f, _ := e.View(); show(f) != "zzc|" {
		t.Errorf("got %q", show(f))
	}
}

// Frames without a count that no prediction gives, such as the first one in
// Vim's insert mode, when keys have been typed ahead.
func TestUnsure(t *testing.T) {
	h := leh.Hint{Room: 20, Ops: leh.DefaultOps}
	e := engine(h, field("a", "", 20))
	e.Off()
	e.Input([]byte("syyy"))
	e.Hint(h, "", field("", "", 20), 0, 4) // it may show s, or s and some y
	e.Input([]byte("#"))
	if f, changed := e.View(); changed {
		t.Errorf("a guess was drawn: %q", show(f))
	}
	e.Hint(h, "", field("yyy", "", 17), 0, 5) // only s, then
	if f, _ := e.View(); show(f) != "yyy#|" {
		t.Errorf("got %q", show(f))
	}
	// Typed at a normal pace there is only one key it can be.
	e.Off()
	e.Input([]byte("\x1bi"))
	e.Hint(h, "", field("yyy", "#", 17), 6, 7)
	e.Input([]byte("b"))
	if f, _ := e.View(); show(f) != "yyyb|#" {
		t.Errorf("after i: got %q", show(f))
	}
	// What a terminal answers to queries at the start is not typing.
	e = &Engine{Width: runeWidth}
	e.Input([]byte("\x1b]11;rgb:0/0/0\x1b\\\x1b[?62c"))
	e.Hint(h, "", field("", "", 20), 0, 23)
	e.Input([]byte("a"))
	if f, _ := e.View(); show(f) != "a|" {
		t.Errorf("after replies: got %q", show(f))
	}
	// Ctrl-A, or that and c, or all three.
	e = engine(h, field("ab", "", 18))
	e.Input([]byte("\x01c\x7fd"))
	e.Hint(h, "", field("zz", "", 18), 0, 3)
	if f, _ := e.View(); show(f) != "zz|" {
		t.Errorf("unsure: got %q", show(f))
	}
	e.Settle(3)
	if f, _ := e.View(); show(f) != "zzd|" {
		t.Errorf("settled: got %q", show(f))
	}
}

// In an indent the program tells of no text before the caret (b=0), so only
// the caret's column says that a key was handled.
func TestNoTextBefore(t *testing.T) {
	h := leh.Hint{Room: 20, Ops: leh.DefaultOps}
	f := field("", "", 20)
	e := engine(h, f)
	e.Input([]byte("ab"))
	f.X = 1
	e.Hint(h, "", f, 0, 1)
	if f, _ := e.View(); show(f) != "b|" || f.X != 2 {
		t.Errorf("got %q at %d", show(f), f.X)
	}
}

// A frame after a key that can't be predicted may look like an earlier one:
// here "d" typed, then a new line with "d" on it.
func TestLooksLikeEarlier(t *testing.T) {
	h := leh.Hint{Room: 20, Ops: leh.DefaultOps}
	e := engine(h, field("", "", 20))
	e.Input([]byte("do\x1bod"))
	e.Input([]byte("k"))
	e.Hint(h, "", field("d", "", 20), 0, 5)
	if f, changed := e.View(); changed {
		t.Errorf("got %q, though it isn't known which d this is", show(f))
	}
	e.Settle(5)
	if f, _ := e.View(); show(f) != "dk|" {
		t.Errorf("got %q once settled", show(f))
	}
}
