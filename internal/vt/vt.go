// Package vt is the part of libghostty that ghossh needs: a screen that can be
// written to and read back by row.
package vt

import (
	"strconv"
	"strings"

	"go.mitchellh.com/libghostty"

	"github.com/bry-guy/ghossh/internal/predict"
)

// Screen is a terminal emulator. It is not safe for concurrent use.
type Screen struct {
	t *libghostty.Terminal
}

func New(cols, rows int) (*Screen, error) { return NewReplying(cols, rows, nil) }

// NewReplying also answers the program's queries, as a user's terminal does.
func NewReplying(cols, rows int, reply func([]byte)) (*Screen, error) {
	opts := []libghostty.TerminalOption{libghostty.WithSize(uint16(cols), uint16(rows))}
	if reply != nil {
		opts = append(opts, libghostty.WithWritePty(func(_ *libghostty.Terminal, b []byte) { reply(b) }))
	}
	t, err := libghostty.NewTerminal(opts...)
	if err != nil {
		return nil, err
	}
	return &Screen{t}, nil
}

func (s *Screen) Close() { s.t.Close() }

func (s *Screen) Write(p []byte) { s.t.VTWrite(p) }

func (s *Screen) Resize(cols, rows int) error {
	return s.t.Resize(uint16(cols), uint16(rows), 0, 0)
}

func (s *Screen) Size() (cols, rows int) {
	c, _ := s.t.Cols()
	r, _ := s.t.Rows()
	return int(c), int(r)
}

// Cursor is the cursor's cell, zero-based.
func (s *Screen) Cursor() (x, y int) {
	cx, _ := s.t.CursorX()
	cy, _ := s.t.CursorY()
	return int(cx), int(cy)
}

func (s *Screen) CursorVisible() bool { v, _ := s.t.CursorVisible(); return v }

// Mark is a cell that is followed as the screen scrolls.
type Mark struct {
	s   *Screen
	ref *libghostty.TrackedGridRef
}

// MarkCursor marks the cursor's cell. It returns nil if that fails.
func (s *Screen) MarkCursor() *Mark {
	x, y := s.Cursor()
	ref, err := s.t.TrackGridRef(libghostty.Point{Tag: libghostty.PointTagActive, X: uint16(x), Y: uint32(y)})
	if err != nil {
		return nil
	}
	return &Mark{s, ref}
}

// Cell is where the marked cell is now; ok is false if it left the screen.
func (m *Mark) Cell() (x, y int, ok bool) {
	if !m.ref.HasValue() {
		return 0, 0, false
	}
	p, err := m.ref.Point(libghostty.PointTagActive)
	return int(p.X), int(p.Y), err == nil
}

func (m *Mark) Close() { m.ref.Close() }

// Alt reports whether the alternate screen is active.
func (s *Screen) Alt() bool {
	a, _ := s.t.ActiveScreen()
	return a == libghostty.ScreenAlternate
}

// Held reports whether a synchronized update is open.
func (s *Screen) Held() bool {
	v, _ := s.t.Mode(libghostty.ModeSynchronizedOutput)
	return v
}

// Ground reports whether the output so far doesn't end inside a sequence.
func (s *Screen) Ground() bool {
	ok, err := s.t.VTGround()
	return err == nil && ok
}

// CanOverlay reports whether escape sequences can be put in the output here
// and undone after: between sequences, no wrap pending, no insert mode.
func (s *Screen) CanOverlay() bool {
	wrap, err := s.t.CursorPendingWrap()
	irm, _ := s.t.Mode(libghostty.ModeInsert)
	return err == nil && s.Ground() && !wrap && !irm
}

// Pen is the SGR parameters new text is written with.
func (s *Screen) Pen() string {
	st, err := s.t.CursorSGRStyle()
	if err != nil {
		return ""
	}
	return sgr(st)
}

// Row reads n cells from x on row y. A wide character's second cell has
// Width 0.
func (s *Screen) Row(y, x, n int) []predict.Glyph {
	out := make([]predict.Glyph, 0, n)
	cols, rows := s.Size()
	if y < 0 || y >= rows || x < 0 {
		return out
	}
	for i := x; i < x+n && i < cols; i++ {
		g := predict.Glyph{Width: 1}
		ref, err := s.t.GridRef(libghostty.Point{Tag: libghostty.PointTagActive, X: uint16(i), Y: uint32(y)})
		if err != nil {
			out = append(out, g)
			continue
		}
		if c, err := ref.Cell(); err == nil {
			switch w, _ := c.Wide(); w {
			case libghostty.CellWideWide:
				g.Width = 2
			case libghostty.CellWideSpacerTail:
				g.Width = 0
			}
			if has, _ := c.HasText(); has {
				if cps, err := ref.Graphemes(); err == nil {
					var b strings.Builder
					for _, cp := range cps {
						b.WriteRune(rune(cp))
					}
					g.Text = b.String()
				}
			}
			if styled, _ := c.HasStyling(); styled {
				if st, err := ref.Style(); err == nil {
					g.Style = sgr(st)
				}
			}
		}
		out = append(out, g)
	}
	return out
}

// Snapshot is VT output that recreates the screen, its modes and scrollback.
func (s *Screen) Snapshot() ([]byte, error) {
	f, err := libghostty.NewFormatter(s.t,
		libghostty.WithFormatterFormat(libghostty.FormatterFormatVT),
		libghostty.WithFormatterExtras(libghostty.FormatterExtrasAll))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.Format()
}

// Text is the screen as plain text, for tests and tools.
func (s *Screen) Text() string {
	cols, rows := s.Size()
	var b strings.Builder
	for y := range rows {
		line := ""
		for _, g := range s.Row(y, 0, cols) {
			switch {
			case g.Width == 0:
			case g.Text == "":
				line += " "
			default:
				line += g.Text
			}
		}
		b.WriteString(strings.TrimRight(line, " "))
		b.WriteByte('\n')
	}
	return b.String()
}

// RuneWidth is the cells a character takes.
func RuneWidth(r rune) int { return int(libghostty.UnicodeCodepointWidth(uint32(r))) }

func sgr(s *libghostty.Style) string {
	if s.IsDefault() {
		return ""
	}
	var p []string
	flag := func(on bool, code string) {
		if on {
			p = append(p, code)
		}
	}
	flag(s.Bold(), "1")
	flag(s.Faint(), "2")
	flag(s.Italic(), "3")
	if u := s.Underline(); u != 0 {
		p = append(p, "4:"+strconv.Itoa(int(u)))
	}
	flag(s.Blink(), "5")
	flag(s.Inverse(), "7")
	flag(s.Invisible(), "8")
	flag(s.Strikethrough(), "9")
	flag(s.Overline(), "53")
	color := func(c libghostty.StyleColor, base string) {
		switch c.Tag {
		case libghostty.StyleColorPalette:
			p = append(p, base+";5;"+strconv.Itoa(int(c.Palette)))
		case libghostty.StyleColorRGB:
			p = append(p, base+";2;"+strconv.Itoa(int(c.RGB.R))+";"+strconv.Itoa(int(c.RGB.G))+";"+strconv.Itoa(int(c.RGB.B)))
		}
	}
	color(s.FgColor(), "38")
	color(s.BgColor(), "48")
	color(s.UnderlineColor(), "58")
	return strings.Join(p, ";")
}
