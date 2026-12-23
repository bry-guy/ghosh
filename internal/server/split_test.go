package server

import "testing"

func TestSplit(t *testing.T) {
	in := "ab\x1b[1m\x1b]7600;?\x1b\\cd\x1b]7600;w=5\x07\x1b]0;t\x07e\x1b]7600;-\x1b\\"
	want := "ab\x1b[1m<?>cd<w=5>\x1b]0;t\x07e<->"
	for size := 1; size <= len(in); size++ {
		var s splitter
		got := ""
		for b := in; b != ""; {
			n := min(size, len(b))
			s.split([]byte(b[:n]), func(p []byte) { got += string(p) }, func(o string) { got += "<" + o + ">" })
			b = b[n:]
		}
		if got != want {
			t.Fatalf("size %d: %q", size, got)
		}
	}
}
