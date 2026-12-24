// Package predict computes what a text field will show once the program has
// handled the keys it has not handled yet (spec section 4). It does no I/O
// and keeps no clock.
package predict

import (
	"slices"
	"strings"

	"github.com/bry-guy/ghossh/leh"
)

// Glyph is one character on screen.
type Glyph struct {
	Text  string // "" for an empty cell
	Style string // SGR parameters
	Width int    // 1 or 2
}

// Field is one row of a text field, split at the caret.
type Field struct {
	Left, Right []Glyph
	// Room is the cells from the caret to the field's end.
	Room int
}

func width(gs []Glyph) int {
	n := 0
	for _, g := range gs {
		n += g.Width
	}
	return n
}

// SameText reports whether two fields show the same text and caret.
func (f Field) SameText(g Field) bool {
	eq := func(a, b Glyph) bool {
		return a.Text == b.Text || strings.TrimSpace(a.Text)+strings.TrimSpace(b.Text) == ""
	}
	return slices.EqualFunc(f.Left, g.Left, eq) && slices.EqualFunc(f.Right, g.Right, eq)
}

// Engine holds the last hint and the input after it.
type Engine struct {
	// Width measures a character in cells.
	Width func(rune) int

	live  bool
	hint  leh.Hint
	style string
	base  Field
	buf   []byte // input from offset start on
	start uint64
}

// Input records bytes sent to the program. Offsets count from the mark.
func (e *Engine) Input(b []byte) {
	e.buf = append(e.buf, b...)
	const limit = 64 << 10 // a paste; not worth replaying
	if n := len(e.buf); n > limit {
		e.drop(e.start + uint64(n))
		e.live = false
	}
}

// Reset restarts the count: everything sent from now on is after the mark.
func (e *Engine) Reset(at uint64) {
	e.live = false
	e.buf, e.start = nil, at
}

func (e *Engine) drop(to uint64) {
	if to <= e.start {
		return
	}
	n := min(to-e.start, uint64(len(e.buf)))
	e.buf = append(e.buf[:0], e.buf[n:]...)
	e.start = to
}

// Hint takes a new frame's hint and the field it describes. delivered is an
// input offset the program had certainly been given when it drew the frame;
// it is used only when the hint has no count.
func (e *Engine) Hint(h leh.Hint, style string, f Field, delivered uint64) {
	switch {
	case h.HasN:
		e.drop(h.N)
	default:
		at, ok := e.match(f)
		if !ok {
			at = delivered
		}
		e.drop(at)
	}
	e.live, e.hint, e.style, e.base = true, h, style, f
}

// Settle says that input before an offset has had whatever effect it will. It
// matters to a hint without a count: a key the program ignores gives no frame
// that would tell.
func (e *Engine) Settle(to uint64) {
	if !e.hint.HasN {
		e.drop(to)
	}
}

// match finds how much input gives field f from the last one (spec 4.4).
func (e *Engine) match(f Field) (uint64, bool) {
	if !e.live {
		return 0, false
	}
	at, found := e.start, false
	e.replay(func(got Field, end uint64) bool {
		if got.SameText(f) {
			at, found = end, true
		}
		return !found
	})
	return at, found
}

// Off ends the current hint.
func (e *Engine) Off() { e.live = false }

// Live reports whether there is a hint to predict from.
func (e *Engine) Live() bool { return e.live }

// Hinted is the last hint.
func (e *Engine) Hinted() leh.Hint { return e.hint }

// Base is the field as the program last drew it.
func (e *Engine) Base() Field { return e.base }

// View is the field with all replayable input applied, and whether any was.
func (e *Engine) View() (f Field, changed bool) {
	f = e.base
	if !e.live {
		return f, false
	}
	first := true
	e.replay(func(got Field, _ uint64) bool {
		f = got
		changed = changed || !first
		first = false
		return true
	})
	return f, changed
}

// replay calls yield with the base field, then after each key it can apply.
func (e *Engine) replay(yield func(Field, uint64) bool) {
	f := Field{slices.Clone(e.base.Left), slices.Clone(e.base.Right), e.base.Room}
	at, b := e.start, e.buf
	if !yield(f, at) {
		return
	}
	for len(b) > 0 {
		k := next(b)
		if k.act == actMore || k.act == actStop {
			return
		}
		if k.act != actNone && !e.apply(&f, k) {
			return
		}
		b = b[k.len:]
		at += uint64(k.len)
		if k.act != actNone && !yield(f, at) {
			return
		}
	}
}

func (e *Engine) apply(f *Field, k key) bool {
	ops := e.hint.Ops
	can := func(o leh.Ops) bool { return ops&o != 0 }
	last := len(f.Left) - 1
	switch k.act {
	case actText:
		w := e.Width(k.r)
		if w < 1 || strings.ContainsRune(e.hint.Not, k.r) {
			return false
		}
		g := Glyph{string(k.r), e.style, w}
		if last >= 0 {
			g.Style = f.Left[last].Style
		}
		switch {
		case can(leh.Insert):
			if width(f.Right)+w >= f.Room {
				return false
			}
		case can(leh.Replace):
			if len(f.Right) > 0 {
				if f.Right[0].Width != w {
					return false
				}
				f.Right = f.Right[1:]
			}
			if w >= f.Room {
				return false
			}
		default:
			return false
		}
		f.Left = append(f.Left, g)
		f.Room -= w
	case actBack:
		if !can(leh.Backspace) || last < 0 {
			return false
		}
		f.Room += f.Left[last].Width
		f.Left = f.Left[:last]
	case actDel:
		if !can(leh.Delete) || len(f.Right) == 0 {
			return false
		}
		f.Right = f.Right[1:]
	case actLeft:
		if !can(leh.Move) || last < 0 {
			return false
		}
		g := f.Left[last]
		f.Left = f.Left[:last]
		f.Right = append([]Glyph{g}, f.Right...)
		f.Room += g.Width
	case actRight:
		if !can(leh.Move) || len(f.Right) == 0 {
			return false
		}
		g := f.Right[0]
		f.Right = f.Right[1:]
		f.Left = append(f.Left, g)
		f.Room -= g.Width
	case actHome:
		if !can(leh.Ends) {
			return false
		}
		f.Room += width(f.Left)
		f.Right = append(slices.Clone(f.Left), f.Right...)
		f.Left = nil
	case actEnd:
		if !can(leh.Ends) {
			return false
		}
		f.Room -= width(f.Right)
		f.Left = append(f.Left, f.Right...)
		f.Right = nil
	}
	return true
}

// Match finds the least input whose prediction satisfies ok, and makes it the
// new base: the input up to there is handled.
func (e *Engine) Match(ok func(Field) bool) (Field, bool) {
	var field Field
	at, found := e.start, false
	e.replay(func(f Field, end uint64) bool {
		if ok(f) {
			field, at, found = f, end, true
		}
		return !found
	})
	if found {
		field = Field{slices.Clone(field.Left), slices.Clone(field.Right), field.Room}
		e.drop(at)
		e.base = field
	}
	return field, found
}

// Handled is how much input the base field shows.
func (e *Engine) Handled() uint64 { return e.start }

// Pending reports whether there is input after the base field, and whether
// what comes first is a key whose effect isn't known. Query replies and the
// like don't count.
func (e *Engine) Pending() (any, stopped bool) {
	for b := e.buf; len(b) > 0; {
		k := next(b)
		if k.act != actNone {
			return true, k.act == actStop
		}
		b = b[k.len:]
	}
	return false, false
}

// EndsStopped reports whether the last input is a key whose effect isn't
// known, such as Enter.
func (e *Engine) EndsStopped() bool {
	last := actNone
	for b := e.buf; len(b) > 0; {
		k := next(b)
		if k.act != actNone {
			last = k.act
		}
		b = b[k.len:]
	}
	return last == actStop
}

// Forget drops all input so far and the field.
func (e *Engine) Forget() { e.Reset(e.start + uint64(len(e.buf))) }
