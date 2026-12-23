package leh

import (
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	for _, h := range []Hint{
		{Room: 60, Ops: DefaultOps, Caret: CaretTerminal},
		{N: 0, HasN: true, Before: 3, After: 2, Room: 9, Ops: Insert | Ends, Not: "([é", Caret: CaretReverse},
		{Room: 1, Ops: Replace, Caret: CaretTerminal},
	} {
		s := h.String()
		body := strings.TrimSuffix(strings.TrimPrefix(s, "\x1b]7600;"), "\x1b\\")
		k, got, err := Parse(body)
		if err != nil || k != KindHint || got != h {
			t.Errorf("%q: got %v %+v %v, want %+v", s, k, got, err, h)
		}
	}
}

func TestParse(t *testing.T) {
	for body, want := range map[string]Kind{
		"?": KindAsk, "-": KindOff, "v=1": KindReply, "v=2:q=1": KindReply,
		"w=5": KindHint, "w=5:zz=1:o=i!": KindHint,
	} {
		if k, _, err := Parse(body); err != nil || k != want {
			t.Errorf("%q: %v %v, want %v", body, k, err, want)
		}
	}
	for _, body := range []string{
		"", "b=1", "w", "w=", "w=-1", "w=+1", "w=5:n=x", "w=5:x=*", "w=5:c=z",
		"w=5:o=ir", "w=70000", "w=5:n=1234567890123456789", "w=5:q=" + strings.Repeat("a", 1024),
	} {
		if _, _, err := Parse(body); err == nil {
			t.Errorf("%q: no error", body)
		}
	}
}
