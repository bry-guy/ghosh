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
	// X is the caret's column. It tells frames apart whose text is not known,
	// such as those in an indent, where there is no Left.
	X int
}

// at moves the caret by n cells.
func (f *Field) at(n int) {
	f.X += n
	f.Room -= n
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
	// more is where else than at start the input that base doesn't show may
	// begin. It is empty when that is known.
	more []uint64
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
	e.buf, e.start, e.more = nil, at, nil
}

func (e *Engine) drop(to uint64) {
	e.more = slices.DeleteFunc(e.more, func(at uint64) bool { return at <= to })
	if to <= e.start {
		return
	}
	n := min(to-e.start, uint64(len(e.buf)))
	e.buf = append(e.buf[:0], e.buf[n:]...)
	e.start = to
}

// Hint takes a new frame's hint and the field it describes. A hint without a
// count needs two input offsets: least, which the program had long before the
// frame, and most, which is all it can have had.
func (e *Engine) Hint(h leh.Hint, style string, f Field, least, most uint64) {
	if h.HasN {
		e.drop(h.N)
		e.more = nil
	} else {
		at := e.matches(f, least, most)
		if late := slices.IndexFunc(at, func(a uint64) bool { return a >= least }); late > 0 {
			at = at[late:]
		}
		if len(at) == 0 {
			at = e.handled(least, most)
		}
		e.drop(at[0])
		e.more = at[1:]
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

// from is every offset at which the input that base doesn't show may begin.
func (e *Engine) from() []uint64 { return append([]uint64{e.start}, e.more...) }

// matches finds how much input gives field f from the last one (spec 4.4). If
// a longer input does too, both lead to the same prediction. But f may also
// come after a key that can't be predicted, and look like an earlier state.
func (e *Engine) matches(f Field, least, most uint64) (at []uint64) {
	if !e.live {
		return nil
	}
	stop := most
	for _, from := range e.from() {
		found := false
		last := from
		e.replay(from, func(got Field, end uint64) bool {
			if !found && got.X == f.X && got.SameText(f) {
				at = append(at, end)
				found = true
			}
			last = end
			return true
		})
		stop = min(stop, last)
	}
	if len(at) > 0 && stop < most {
		at = append(at, e.handled(max(least, stop), most)...)
	}
	slices.Sort(at)
	return slices.Compact(at)
}

// handled lists how much input a frame that can't be predicted may show: at
// least one key more than least, and not more than most.
func (e *Engine) handled(least, most uint64) (at []uint64) {
	least = max(least, e.start)
	most = max(least, min(most, e.start+uint64(len(e.buf))))
	for i := least; i < most; {
		b := e.buf[i-e.start:]
		k := next(b)
		n := uint64(k.len)
		if k.act == actStop && b[0] == 0x1b && b[1] != '[' && b[1] != 'O' && i+1 < most {
			at = append(at, i+1) // Esc by itself, if there was time between
		}
		if i += n; i < most {
			at = append(at, i)
		}
	}
	const limit = 32
	return append(at[max(0, len(at)-limit):], most)
}

// Off ends the current hint.
func (e *Engine) Off() { e.live = false }

// Live reports whether there is a hint to predict from.
func (e *Engine) Live() bool { return e.live }

// Hinted is the last hint.
func (e *Engine) Hinted() leh.Hint { return e.hint }

// Base is the field as the program last drew it.
func (e *Engine) Base() Field { return e.base }

// View is the field with all replayable input applied, and whether that differs
// from what the program drew.
// While it isn't known where that input begins, every possibility must agree.
func (e *Engine) View() (f Field, changed bool) {
	if !e.live {
		return e.base, false
	}
	for i, from := range e.from() {
		last := e.base
		e.replay(from, func(got Field, _ uint64) bool {
			last = got
			return true
		})
		if i > 0 && !last.SameText(f) {
			return e.base, false
		}
		f = last
	}
	return f, !f.SameText(e.base)
}

// replay calls yield with the base field, then after each key from an offset
// on that it can apply.
func (e *Engine) replay(at uint64, yield func(Field, uint64) bool) {
	f := Field{slices.Clone(e.base.Left), slices.Clone(e.base.Right), e.base.Room, e.base.X}
	b := e.buf[at-e.start:]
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
		f.at(w)
	case actBack:
		if !can(leh.Backspace) || last < 0 {
			return false
		}
		f.at(-f.Left[last].Width)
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
		f.at(-g.Width)
	case actRight:
		if !can(leh.Move) || len(f.Right) == 0 {
			return false
		}
		g := f.Right[0]
		f.Right = f.Right[1:]
		f.Left = append(f.Left, g)
		f.at(g.Width)
	case actHome:
		if !can(leh.Ends) {
			return false
		}
		f.at(-width(f.Left))
		f.Right = append(slices.Clone(f.Left), f.Right...)
		f.Left = nil
	case actEnd:
		if !can(leh.Ends) {
			return false
		}
		f.at(width(f.Right))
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
	e.replay(e.start, func(f Field, end uint64) bool {
		if ok(f) {
			field, at, found = f, end, true
		}
		return !found
	})
	if found {
		e.more = nil
		field = Field{slices.Clone(field.Left), slices.Clone(field.Right), field.Room, field.X}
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
