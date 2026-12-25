package client

import (
	"slices"
	"strconv"
	"strings"

	"github.com/bry-guy/ghossh/internal/predict"
	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/leh"
)

// overlay draws predictions over the user's terminal. screen follows what the
// server sent and never holds a prediction, so it is what to erase back to.
type overlay struct {
	screen *vt.Screen
	engine predict.Engine

	// The hinted field on screen: row y, cells from x, caret at x+before.
	y, x, before int
	alt          bool
	cells        []predict.Glyph
	pen          string

	// A hint waits here until its frame has been drawn (spec 3.2).
	waiting *waiting
	drawn   []int // columns now showing a prediction
	moved   bool  // the cursor is at the predicted caret
}

type waiting struct {
	hint        leh.Hint
	least, most uint64 // see predict.Engine.Hint
	pen         string
	at          *vt.Mark
}

func newOverlay(s *vt.Screen) *overlay {
	return &overlay{screen: s, engine: predict.Engine{Width: vt.RuneWidth}}
}

// hint takes a hint at the screen's cursor.
func (o *overlay) hint(h leh.Hint, least, most uint64) {
	o.off()
	if m := o.screen.MarkCursor(); m != nil {
		o.waiting = &waiting{h, least, most, o.screen.Pen(), m}
	}
}

// off ends the hint. The engine keeps its field, to match the next one.
func (o *overlay) off() {
	if o.waiting != nil {
		o.waiting.at.Close()
		o.waiting = nil
	}
}

// handled says that no more frames will come for input before an offset.
func (o *overlay) handled(to uint64) {
	if w := o.waiting; w == nil {
		o.engine.Settle(to)
	} else if !w.hint.HasN {
		w.least = max(w.least, to)
		w.most = max(w.most, to)
	}
}

// settle is called when the output so far can be shown. It starts the hint
// that came with it, or ends the last one if its row has changed.
func (o *overlay) settle() {
	if o.screen.Held() {
		return
	}
	if o.waiting == nil {
		o.check()
		return
	}
	w := o.waiting
	x, y, ok := w.at.Cell()
	o.off()
	if !ok {
		o.engine.Off()
		return
	}
	o.start(w, x, y)
}

func (o *overlay) start(w *waiting, cx, cy int) {
	h := w.hint
	cols, _ := o.screen.Size()
	h.Room = min(h.Room, cols-cx)
	if h.Before > cx || h.After > h.Room {
		o.engine.Off()
		return
	}
	cells := o.screen.Row(cy, cx-h.Before, h.Before+h.Room)
	f := predict.Field{Room: h.Room, X: cx}
	for i, g := range cells {
		if i >= h.Before+h.After {
			break
		}
		if g.Width == 0 {
			if i == 0 || i == h.Before {
				o.engine.Off() // the hint cuts a wide character
				return
			}
			continue
		}
		if g.Text == "" {
			g.Text = " "
		}
		if i == h.Before && h.Caret == leh.CaretReverse {
			g.Style = unreverse(g.Style)
		}
		if i < h.Before {
			f.Left = append(f.Left, g)
		} else {
			f.Right = append(f.Right, g)
		}
	}
	o.y, o.x, o.before, o.alt = cy, cx-h.Before, h.Before, o.screen.Alt()
	o.cells, o.pen = cells, w.pen
	o.engine.Hint(h, w.pen, f, w.least, w.most)
}

// check ends the hint if output changed its row (spec 4.5).
func (o *overlay) check() {
	if o.engine.Live() && (o.alt != o.screen.Alt() || !slices.Equal(o.cells, o.screen.Row(o.y, o.x, len(o.cells)))) {
		o.engine.Off()
	}
}

func unreverse(style string) string {
	p := strings.Split(style, ";")
	for i := 0; i < len(p); i++ {
		switch p[i] {
		case "38", "48", "58": // a color's numbers are not attributes
			if i+1 < len(p) && p[i+1] == "5" {
				i += 2
			} else {
				i += 4
			}
		case "7":
			return strings.Join(slices.Delete(p, i, i+1), ";")
		}
	}
	return style
}

func reverse(style string) string {
	if style == "" {
		return "7"
	}
	if plain := unreverse(style); plain != style {
		return plain
	}
	return "7;" + style
}

// want is the field's cells with the prediction applied, and the caret's index.
func (o *overlay) want(f predict.Field) ([]predict.Glyph, int) {
	out := make([]predict.Glyph, 0, len(o.cells))
	caret := 0
	put := func(gs []predict.Glyph) {
		for _, g := range gs {
			out = append(out, g)
			if g.Width == 2 {
				out = append(out, predict.Glyph{})
			}
		}
	}
	put(f.Left)
	caret = len(out)
	put(f.Right)
	painted := o.engine.Hinted().Caret == leh.CaretReverse
	for i := len(out); i < len(o.cells); i++ {
		g := o.cells[i]
		if strings.TrimSpace(g.Text) != "" || g.Width != 1 || painted && i == o.before {
			g = predict.Glyph{Text: " ", Style: o.pen, Width: 1}
		}
		out = append(out, g)
	}
	out = out[:min(len(out), len(o.cells))]
	if painted && caret < len(out) {
		out[caret].Style = reverse(out[caret].Style)
		if out[caret].Text == "" {
			out[caret].Text = " "
		}
	}
	return out, caret
}

// erase puts back the real cells and cursor.
func (o *overlay) erase(b []byte) []byte {
	if len(o.drawn) == 0 && !o.moved {
		return b
	}
	if len(o.drawn) > 0 {
		b = o.paint(b, o.cells, o.drawn)
	}
	cx, cy := o.screen.Cursor()
	from := cy
	if o.moved || len(o.drawn) > 0 {
		from = o.y
	}
	b = move(b, from, cy, cx)
	b = style(b, o.screen.Pen())
	o.drawn, o.moved = nil, false
	return b
}

// draw shows the current prediction, if there is one. Nothing may be drawn
// already.
func (o *overlay) draw(b []byte) []byte {
	f, changed := o.engine.View()
	if !changed || !o.screen.CanOverlay() || o.screen.Held() {
		return b
	}
	// The cursor rests at the caret. If it is elsewhere, something else may be
	// reading, such as a password prompt (spec 4.5).
	if x, y := o.screen.Cursor(); y != o.y || x != o.x+o.before {
		return b
	}
	want, caret := o.want(f)
	var diff []int
	for i := range want {
		if i < len(o.cells) && !same(want[i], o.cells[i]) {
			diff = append(diff, i)
		}
	}
	cx, cy := o.screen.Cursor()
	b = move(b, cy, o.y, o.x)
	b = o.paint(b, want, diff)
	o.drawn = diff
	if o.engine.Hinted().Caret == leh.CaretTerminal {
		o.moved = true
		b = move(b, o.y, o.y, o.x+caret)
	} else {
		b = move(b, o.y, cy, cx)
	}
	return style(b, o.screen.Pen())
}

func same(a, b predict.Glyph) bool {
	if a.Text == " " {
		a.Text = ""
	}
	if b.Text == " " {
		b.Text = ""
	}
	return a == b
}

// paint writes the cells at the given indexes. The cursor must be on row y.
func (o *overlay) paint(b []byte, cells []predict.Glyph, at []int) []byte {
	next, last := -1, "?"
	for _, i := range at {
		g := cells[i]
		if g.Width == 0 {
			continue // drawn with the cell before it
		}
		if i != next {
			b = move(b, o.y, o.y, o.x+i)
		}
		if g.Style != last {
			b, last = style(b, g.Style), g.Style
		}
		if g.Text == "" {
			g.Text = " "
		}
		b = append(b, g.Text...)
		next = i + g.Width
	}
	return b
}

// move goes from one row to a column on another. Rows are relative, because
// the two terminals may count them differently.
func move(b []byte, from, to, x int) []byte {
	if d := to - from; d > 0 {
		b = append(strconv.AppendInt(append(b, "\x1b["...), int64(d), 10), 'B')
	} else if d < 0 {
		b = append(strconv.AppendInt(append(b, "\x1b["...), int64(-d), 10), 'A')
	}
	return append(strconv.AppendInt(append(b, "\x1b["...), int64(x+1), 10), 'G')
}

func style(b []byte, s string) []byte {
	b = append(b, "\x1b[0"...)
	if s != "" {
		b = append(append(b, ';'), s...)
	}
	return append(b, 'm')
}
