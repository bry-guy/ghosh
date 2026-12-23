package vt

import (
	"strings"
	"testing"
)

func TestScreen(t *testing.T) {
	s, err := New(20, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Write([]byte("a\x1b[1;38;5;2mb\x1b[0m日c\x1b[7m"))
	r := s.Row(0, 0, 6)
	if r[0].Text != "a" || r[1].Style != "1;38;5;2" || r[2].Width != 2 || r[3].Width != 0 || r[4].Text != "c" {
		t.Errorf("row: %+v", r)
	}
	if x, y := s.Cursor(); x != 5 || y != 0 || s.Pen() != "7" {
		t.Errorf("cursor %d,%d pen %q", x, y, s.Pen())
	}
	if !s.CanOverlay() {
		t.Error("ground expected")
	}
	s.Write([]byte("\x1b[3"))
	if s.CanOverlay() {
		t.Error("mid-sequence")
	}
	s.Write([]byte("1mred"))
	snap, err := s.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	u, _ := New(20, 4)
	defer u.Close()
	u.Write(snap)
	if u.Text() != s.Text() || !strings.HasPrefix(u.Text(), "ab日cred") {
		t.Errorf("snapshot %q gives %q", snap, u.Text())
	}
}
