// Package client connects the user's terminal to a session.
package client

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/bry-guy/ghosh/internal/vt"
	"github.com/bry-guy/ghosh/internal/wire"
	"github.com/bry-guy/ghosh/leh"
)

type Size struct{ Cols, Rows int }

type Config struct {
	In     io.Reader // raw bytes from the terminal
	Out    io.Writer
	Size   Size
	Resize <-chan Size
	// Dial opens a connection to the server. It is called again when one is
	// lost.
	Dial      func() (io.ReadWriteCloser, error)
	Cmd, Env  []string
	NoPredict bool
}

type frame struct {
	conn int
	typ  wire.Type
	b    []byte
	err  error
}

type client struct {
	Config
	screen *vt.Screen
	over   *overlay
	conn   io.ReadWriteCloser
	gen    int
	frames chan frame
	group  []frame // events waiting for the rest of their group

	session string
	seq     uint64 // next event wanted
	sent    uint64 // input bytes sent or waiting
	unacked []byte // input the server may not have
	acked   uint64
}

var errGone = errors.New("the session has ended")

// Run attaches until the program ends and returns its exit code.
func Run(cfg Config) (int, error) {
	screen, err := vt.New(cfg.Size.Cols, cfg.Size.Rows)
	if err != nil {
		return 1, err
	}
	defer screen.Close()
	c := &client{Config: cfg, screen: screen, over: newOverlay(screen), frames: make(chan frame, 256)}
	if err := c.connect(); err != nil {
		return 1, err
	}
	defer func() { c.conn.Close() }()

	keys := make(chan []byte)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			b := make([]byte, 32<<10)
			n, err := c.In.Read(b)
			if n > 0 {
				select {
				case keys <- b[:n]:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		select {
		case b := <-keys:
			c.key(b)
		case s := <-c.Resize:
			c.resize(s)
		case f := <-c.frames:
			code, exited, err := c.batch(f)
			if exited || err != nil {
				return code, err
			}
		}
	}
}

func (c *client) connect() error {
	conn, err := c.Dial()
	if err != nil {
		return err
	}
	hello := wire.HelloMsg{V: wire.Version, Session: c.session, Seq: c.seq, Cols: c.Size.Cols, Rows: c.Size.Rows, Cmd: c.Cmd, Env: c.Env}
	if err := wire.WriteJSON(conn, wire.Hello, hello); err != nil {
		conn.Close()
		return err
	}
	t, b, err := wire.Read(conn)
	var w wire.WelcomeMsg
	if err == nil && (t != wire.Welcome || json.Unmarshal(b, &w) != nil) {
		err = errors.New("unexpected reply from the server")
	}
	if err != nil {
		conn.Close()
		return err
	}
	if w.Err != "" {
		conn.Close()
		return errors.Join(errGone, errors.New(w.Err))
	}
	c.session = w.Session
	c.conn = conn
	c.gen++
	go func(gen int) {
		for {
			t, b, err := wire.Read(conn)
			c.frames <- frame{gen, t, b, err}
			if err != nil {
				return
			}
		}
	}(c.gen)
	c.ack(w.In)
	if len(c.unacked) > 0 {
		_ = wire.Write(conn, wire.Input, wire.U64(c.acked), c.unacked)
	}
	return nil
}

func (c *client) reconnect() error {
	c.conn.Close()
	wait := 100 * time.Millisecond
	for {
		err := c.connect()
		if err == nil || errors.Is(err, errGone) {
			return err
		}
		time.Sleep(wait)
		wait = min(wait*2, 3*time.Second)
	}
}

func (c *client) ack(to uint64) {
	if to > c.acked && to <= c.sent {
		c.unacked = append(c.unacked[:0], c.unacked[to-c.acked:]...)
		c.acked = to
	}
}

func (c *client) key(b []byte) {
	c.over.engine.Input(b)
	c.show(nil)
	_ = wire.Write(c.conn, wire.Input, wire.U64(c.sent), b)
	c.sent += uint64(len(b))
	c.unacked = append(c.unacked, b...)
}

func (c *client) resize(s Size) {
	if s == c.Size {
		return
	}
	c.Size = s
	c.over.engine.Off()
	c.over.drawn, c.over.moved = nil, false
	_ = c.screen.Resize(s.Cols, s.Rows)
	b := binary.BigEndian.AppendUint16(nil, uint16(s.Cols))
	_ = wire.Write(c.conn, wire.Resize, binary.BigEndian.AppendUint16(b, uint16(s.Rows)))
}

// batch takes f. When its group is complete it is drawn as one update.
func (c *client) batch(f frame) (code int, exited bool, err error) {
	if f.conn != c.gen {
		return 0, false, nil
	}
	if f.err != nil {
		c.group = nil // the server sends it again
		return 1, false, c.reconnect()
	}
	c.group = append(c.group, f)
	if f.typ&wire.More != 0 {
		return 0, false, nil
	}
	group := c.group
	c.group = nil

	out := c.over.erase(nil)
	for _, f := range group {
		switch t := f.typ &^ wire.More; t {
		case wire.Output, wire.Hint, wire.Exit:
			seq, delivered, b, err := wire.Event(f.b)
			if err != nil {
				return 1, false, err
			}
			c.seq = seq + 1
			c.ack(delivered)
			switch t {
			case wire.Output:
				c.screen.Write(b)
				out = append(out, b...)
			case wire.Hint:
				c.hint(string(b), delivered)
			case wire.Exit:
				var x wire.ExitMsg
				_ = json.Unmarshal(b, &x)
				c.over.engine.Off()
				c.show(out)
				return x.Code, true, nil
			}
		}
	}
	c.over.settle()
	c.show(out)
	return 0, false, nil
}

func (c *client) hint(seq string, delivered uint64) {
	const start, end = len("\x1b]7600;"), len("\x1b\\")
	if c.NoPredict || len(seq) < start+end {
		c.over.off()
		c.over.engine.Off()
		return
	}
	kind, h, err := leh.Parse(seq[start : len(seq)-end])
	if err != nil || kind != leh.KindHint {
		c.over.off()
		c.over.engine.Off()
		return
	}
	c.over.hint(h, delivered)
}

// show writes out, which already ends any drawn prediction, and then the
// current prediction, as one update.
func (c *client) show(out []byte) {
	b := c.over.erase(nil)
	b = append(b, out...)
	n := len(b)
	b = c.over.draw(b)
	if len(b) == 0 {
		return
	}
	if (len(b) > n || n > len(out)) && !c.screen.Held() && c.screen.CanOverlay() {
		b = append(append([]byte("\x1b[?2026h"), b...), "\x1b[?2026l"...)
	}
	_, _ = c.Out.Write(b)
}
