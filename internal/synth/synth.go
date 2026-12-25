// Package synth makes hints for programs that send none. It runs beside the
// program, where output follows input at once, and only claims what it has
// seen: it keeps a model of the text typed since a known point, and gives a
// hint while the screen agrees with the model.
package synth

import (
	"strings"
	"time"

	"github.com/bry-guy/ghossh/internal/predict"
	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/leh"
)

const (
	// GiveUp is how long the screen may disagree with the model.
	GiveUp = 150 * time.Millisecond
	// margin is kept free at the end of a row, where programs wrap early.
	margin = 2
)

var ops = leh.DefaultOps

// commands are characters that agents take for a command when they come first:
// "?" for help, "!" for a shell. At the start they are left to the program.
const commands = "?!/@#&"

type Synth struct {
	screen *vt.Screen
	engine predict.Engine

	x, y    int  // where the model's text starts
	have    bool // there is a model
	trusted bool // and the program has echoed into it
	badFrom time.Time

	prompts *Prompts
	program func() string // name of the program in the foreground
}

func New(screen *vt.Screen, prompts *Prompts, program func() string) *Synth {
	return &Synth{screen: screen, engine: predict.Engine{Width: vt.RuneWidth}, prompts: prompts, program: program}
}

// Input records bytes just given to the program.
func (s *Synth) Input(b []byte) {
	if !s.have {
		s.anchor()
	}
	s.engine.Input(b)
}

// Stopped reports whether the input ends in a key that may not have a visible
// effect, such as Enter in an empty field.
func (s *Synth) Stopped() bool { return s.engine.EndsStopped() }

// anchor starts an empty model at the cursor.
func (s *Synth) anchor() {
	s.engine.Forget()
	s.x, s.y = s.screen.Cursor()
	cols, _ := s.screen.Size()
	s.engine.Hint(leh.Hint{Ops: ops, Room: cols - s.x}, "", predict.Field{Room: cols - s.x}, s.engine.Handled(), s.engine.Handled())
	s.have, s.trusted, s.badFrom = true, false, time.Time{}
}

// Forget drops the model, when input goes somewhere else.
func (s *Synth) Forget() {
	s.engine.Forget()
	s.have, s.trusted = false, false
}

// Verdict is what the screen says about the model.
type Verdict int

const (
	None  Verdict = iota // nothing to say
	Hint                 // the hint is good
	Wait                 // the screen may be half drawn
	Wrong                // the last hint no longer holds
)

// Look compares the screen with the model. Call it after output.
func (s *Synth) Look(now time.Time) (leh.Hint, Verdict) {
	if !s.have {
		return s.atPrompt()
	}
	any, stopped := s.engine.Pending()
	// "dog" and then Left leaves the cursor where "do" does. Only the text
	// after it tells them apart, so look for a match with none first.
	f, ok := s.engine.Match(func(f predict.Field) bool {
		return s.shows(f) && s.blank(s.x+cells(f.Left)+cells(f.Right), false) > 0
	})
	if !ok {
		f, ok = s.engine.Match(s.shows)
	}
	if ok {
		s.badFrom = time.Time{}
		if text := len(f.Left) + len(f.Right); text > 0 && !s.trusted {
			s.trusted = true
			s.prompts.learn(s.program(), s.prompt())
		}
		// Past here is a key we can't model: the text may change in any way.
		if _, stopped = s.engine.Pending(); stopped {
			s.drop()
			return leh.Hint{}, Wrong // until the next look
		}
		if !s.trusted {
			return leh.Hint{}, None
		}
		return s.hint(f)
	}
	if stopped || !any || s.engine.EndsStopped() && s.known() {
		was := s.trusted
		s.drop()
		if h, v := s.atPrompt(); v == Hint {
			return h, v
		}
		if was {
			return leh.Hint{}, Wrong
		}
		return leh.Hint{}, None
	}
	if s.badFrom.IsZero() {
		s.badFrom = now
	}
	if now.Sub(s.badFrom) < GiveUp {
		return leh.Hint{}, Wait
	}
	s.drop()
	if h, v := s.atPrompt(); v == Hint { // it has moved
		return h, v
	}
	return leh.Hint{}, Wrong
}

func (s *Synth) drop() {
	s.engine.Forget()
	s.have, s.trusted = false, false
}

// shows reports whether the model's text is on screen, with the cursor in it.
func (s *Synth) shows(f predict.Field) bool {
	cx, cy := s.screen.Cursor()
	left := cells(f.Left)
	if cy != s.y || cx != s.x+left {
		return false
	}
	at := s.x
	for _, g := range append(f.Left[:len(f.Left):len(f.Left)], f.Right...) {
		c := s.screen.Row(s.y, at, 1)
		if len(c) == 0 || strings.TrimSpace(c[0].Text) != strings.TrimSpace(g.Text) {
			return false
		}
		at += g.Width
	}
	// With nothing typed yet there is no text to check.
	return true
}

func cells(gs []predict.Glyph) int {
	n := 0
	for _, g := range gs {
		n += g.Width
	}
	return n
}

func (s *Synth) hint(f predict.Field) (leh.Hint, Verdict) {
	b, a := cells(f.Left), cells(f.Right)
	h := leh.Hint{N: s.engine.Handled(), HasN: true, Before: b, After: a, Ops: ops, Caret: s.caret()}
	if b == 0 && !IsShell(s.program()) {
		h.Not = commands
	}
	h.Room = a + s.blank(s.x+b+a, b+a == 0) - margin
	if h.Room <= a {
		return leh.Hint{}, Wrong
	}
	return h, Hint
}

func (s *Synth) caret() leh.Caret {
	if !s.screen.CursorVisible() {
		x, y := s.screen.Cursor()
		if c := s.screen.Row(y, x, 1); len(c) == 1 && hasReverse(c[0].Style) {
			return leh.CaretReverse
		}
	}
	return leh.CaretTerminal
}

func hasReverse(style string) bool { return hasAttr(style, "7") }

func hasAttr(style, attr string) bool {
	first, _, _ := strings.Cut(style, "8;") // attributes come before colors
	for p := range strings.SplitSeq(first, ";") {
		if p == attr {
			return true
		}
	}
	return false
}

// blank counts empty cells on the model's row from x on. In an empty field a
// faint text is a placeholder, which goes away with the first key.
func (s *Synth) blank(x int, empty bool) int {
	cols, _ := s.screen.Size()
	n := 0
	for _, c := range s.screen.Row(s.y, x, cols-x) {
		if strings.TrimSpace(c.Text) != "" && !(empty && (n == 0 && hasReverse(c.Style) || hasAttr(c.Style, "2"))) {
			break
		}
		n++
	}
	return n
}

// prompt is the text left of the model on its row.
func (s *Synth) prompt() string {
	var b strings.Builder
	for _, c := range s.screen.Row(s.y, 0, s.x) {
		if c.Text == "" && c.Width > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(c.Text)
	}
	return b.String()
}

// known reports whether the cursor is in an empty field after a prompt that
// typing was echoed at before.
func (s *Synth) known() bool {
	x, y := s.x, s.y
	defer func() { s.x, s.y = x, y }()
	s.x, s.y = s.screen.Cursor()
	cols, _ := s.screen.Size()
	return s.blank(s.x, true) >= cols/4 && s.prompts.known(s.program(), s.prompt())
}

// atPrompt gives a hint for an empty field after a known prompt.
func (s *Synth) atPrompt() (leh.Hint, Verdict) {
	if !s.known() {
		return leh.Hint{}, None
	}
	s.anchor()
	s.trusted = true
	return s.hint(predict.Field{})
}
