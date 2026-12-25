// Package client connects the user's terminal to a session.
package client

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/internal/wire"
	"github.com/bry-guy/ghossh/leh"
)

type Size struct{ Cols, Rows int }

type Config struct {
	In     io.Reader // raw bytes from the terminal
	Out    io.Writer
	Size   Size
	Resize <-chan Size
	// Dial opens a connection to the server. It is called again when one is
	// lost.
	Dial func() (io.ReadWriteCloser, error)
	// Clip opens a connection to this machine's clipboard server.
	Clip      func() (net.Conn, error)
	Session   string // resume this one
	Cmd, Env  []string
	NoPredict bool
	NoGuess   bool // predict only where the program sends hints
	// Ready is called once, when first connected.
	Ready func(session string)
	// Fatal reports whether an error from Dial is no use trying again after.
	Fatal func(error) bool
	// Closed gets a value when the user's window is gone. The session ends
	// too, unless Keep is set.
	Closed <-chan os.Signal
	Keep   bool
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

	joined  chan joined
	heard   time.Time // when the server last sent anything
	streams map[uint32]net.Conn
	tail    string // the last keys, to spot the way out while offline

	id      string // this window
	session string
	seq     uint64 // next event wanted
	unseen  int    // bytes shown since the last Ack
	sent    uint64 // input bytes sent or waiting
	unacked []byte // input the server may not have
	acked   uint64
}

// joined is the outcome of a connection attempt.
type joined struct {
	conn    io.ReadWriteCloser
	welcome wire.WelcomeMsg
	err     error
}

// ErrLeft is returned when the user left a session that can't be reached.
var ErrLeft = errors.New("disconnected; the session is still there")

// ErrTaken is returned when the session was opened in another window.
var ErrTaken = errors.New("the session was opened in another window")

// ErrClosed is returned when the user closed the window.
var ErrClosed = errors.New("closed")

var errGone = errors.New("the session has ended")

const (
	pingEvery = 3 * time.Second
	deadAfter = 10 * time.Second
	// closeWait is how long to try to end the session after its window has
	// closed.
	closeWait = 10 * time.Second
)

// Run attaches until the program ends and returns its exit code.
func Run(cfg Config) (int, error) {
	screen, err := vt.New(cfg.Size.Cols, cfg.Size.Rows)
	if err != nil {
		return 1, err
	}
	defer screen.Close()
	c := &client{Config: cfg, id: rand.Text(), session: cfg.Session, screen: screen, over: newOverlay(screen), frames: make(chan frame, 256), joined: make(chan joined, 1), streams: map[uint32]net.Conn{}}
	j := c.connect(c.hello())
	if j.err != nil {
		return 1, j.err
	}
	c.join(j)
	if cfg.Ready != nil {
		cfg.Ready(c.session)
	}
	defer func() { c.lose() }()
	ping := time.NewTicker(pingEvery)
	defer ping.Stop()

	keys := make(chan []byte)
	eof := make(chan struct{})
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
				close(eof)
				return
			}
		}
	}()

	for {
		select {
		case b := <-keys:
			if c.leaving(b) {
				return 1, ErrLeft
			}
			c.key(b)
		case <-c.Closed:
			return 255, c.close()
		case <-eof:
			return 255, c.close()
		case <-ping.C:
			if c.conn == nil {
				continue
			}
			if time.Since(c.heard) > deadAfter {
				c.lose()
				c.rejoin()
				continue
			}
			c.send(wire.Ping)
			c.send(wire.Ack, wire.U64(c.seq))
		case j := <-c.joined:
			if j.err != nil {
				return 1, j.err
			}
			c.join(j)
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

func (c *client) hello() wire.HelloMsg {
	return wire.HelloMsg{V: wire.Version, Session: c.session, Seq: c.seq, Client: c.id, Again: c.gen > 0, NoGuess: c.NoGuess, Cols: c.Size.Cols, Rows: c.Size.Rows, Cmd: c.Cmd, Env: c.Env}
}

// connect dials and says hello. It doesn't touch the client's state, so it
// can run beside it.
func (c *client) connect(hello wire.HelloMsg) (j joined) {
	conn, err := c.Dial()
	if err != nil {
		return joined{err: err}
	}
	defer func() {
		if j.err != nil {
			conn.Close()
		}
	}()
	if err := wire.WriteJSON(conn, wire.Hello, hello); err != nil {
		return joined{err: err}
	}
	t, b, err := wire.Read(conn)
	if err != nil {
		return joined{err: err}
	}
	if t != wire.Welcome || json.Unmarshal(b, &j.welcome) != nil {
		return joined{err: errors.New("unexpected reply from the server")}
	}
	if j.welcome.Taken {
		return joined{err: ErrTaken}
	}
	if j.welcome.Err != "" {
		return joined{err: fmt.Errorf("%w: %s", errGone, j.welcome.Err)}
	}
	j.conn = conn
	return j
}

// join starts using a new connection.
func (c *client) join(j joined) {
	c.session, c.conn, c.heard = j.welcome.Session, j.conn, time.Now()
	c.gen++
	go func(gen int) {
		for {
			t, b, err := wire.Read(j.conn)
			c.frames <- frame{gen, t, b, err}
			if err != nil {
				return
			}
		}
	}(c.gen)
	if c.gen == 1 { // someone may have typed before us
		c.sent, c.acked = j.welcome.In, j.welcome.In
		c.over.engine.Reset(j.welcome.In)
	}
	c.ack(j.welcome.In)
	c.send(wire.Resize, size(c.Size))
	if len(c.unacked) > 0 {
		c.send(wire.Input, wire.U64(c.acked), c.unacked)
	}
}

// lose drops the connection. Typing goes on.
func (c *client) lose() {
	if c.conn != nil {
		c.conn.Close()
		c.conn = nil
	}
	c.gen++
	c.group = nil // the server sends it again
	for id, s := range c.streams {
		s.Close()
		delete(c.streams, id)
	}
}

func (c *client) rejoin() {
	hello := c.hello()
	go func() {
		wait := 100 * time.Millisecond
		for {
			j := c.connect(hello)
			if j.err == nil || errors.Is(j.err, errGone) || errors.Is(j.err, ErrTaken) || c.Fatal != nil && c.Fatal(j.err) {
				c.joined <- j
				return
			}
			time.Sleep(wait)
			wait = min(wait*2, time.Second)
		}
	}()
}

// send writes a frame if there is a connection. Errors show up on the reader.
func (c *client) send(t wire.Type, parts ...[]byte) {
	if c.conn != nil {
		_ = wire.Write(c.conn, t, parts...)
	}
}

// leaving reports whether the user typed ssh's way out, Enter ~ . , while
// there is no connection.
func (c *client) leaving(b []byte) bool {
	c.tail += string(b)
	c.tail = c.tail[max(0, len(c.tail)-3):]
	return c.conn == nil && c.tail == "\r~."
}

func size(s Size) []byte {
	b := binary.BigEndian.AppendUint16(nil, uint16(s.Cols))
	return binary.BigEndian.AppendUint16(b, uint16(s.Rows))
}

func (c *client) ack(to uint64) {
	if to > c.acked && to <= c.sent {
		c.unacked = append(c.unacked[:0], c.unacked[to-c.acked:]...)
		c.acked = to
	}
}

func (c *client) key(b []byte) {
	c.over.engine.Input(b)
	c.show(nil, c.screen.Ground())
	c.send(wire.Input, wire.U64(c.sent), b)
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
	c.send(wire.Resize, size(s))
}

// batch takes f. When its group is complete it is drawn as one update.
func (c *client) batch(f frame) (code int, exited bool, err error) {
	if f.conn != c.gen {
		return 0, false, nil
	}
	if f.err != nil {
		c.lose()
		c.rejoin()
		return 0, false, nil
	}
	c.heard = time.Now()
	switch f.typ {
	case wire.Pong:
		return 0, false, nil
	case wire.Taken:
		return 1, false, ErrTaken
	case wire.Open, wire.Data, wire.Close:
		c.stream(f.typ, f.b)
		return 0, false, nil
	}
	c.group = append(c.group, f)
	if f.typ&wire.More != 0 {
		return 0, false, nil
	}
	group := c.group
	c.group = nil

	whole := c.screen.Ground() // out doesn't start inside a sequence
	out := c.over.erase(nil)
	for _, f := range group {
		switch t := f.typ &^ wire.More; t {
		case wire.Output, wire.Hint, wire.Settled, wire.Exit:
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
				c.hint(b)
			case wire.Settled:
				c.over.handled(delivered)
			case wire.Exit:
				var x wire.ExitMsg
				_ = json.Unmarshal(b, &x)
				c.over.engine.Off()
				c.show(out, whole)
				c.finish()
				return x.Code, true, nil
			}
		}
	}
	c.over.settle()
	c.show(out, whole)
	if c.unseen += len(out); c.unseen > 32<<10 {
		c.unseen = 0
		c.send(wire.Ack, wire.U64(c.seq))
	}
	return 0, false, nil
}

// finish tells the server that all has arrived, and waits a moment for it to
// hear that.
func (c *client) finish() {
	c.send(wire.Ack, wire.U64(c.seq))
	late := time.After(time.Second)
	for {
		select {
		case f := <-c.frames:
			if f.conn == c.gen && f.err != nil {
				return
			}
		case <-late:
			return
		}
	}
}

// close ends the session with its window, if it can be reached.
func (c *client) close() error {
	if c.Keep {
		return ErrClosed
	}
	c.send(wire.Hangup)
	late := time.After(closeWait)
	for {
		select {
		case j := <-c.joined:
			if j.err != nil {
				return ErrClosed
			}
			c.join(j)
			c.send(wire.Hangup)
		case f := <-c.frames:
			switch {
			case f.conn != c.gen:
			case f.err != nil:
				c.lose()
				c.rejoin()
			case f.typ == wire.Hangup, f.typ == wire.Taken, f.typ&^wire.More == wire.Exit:
				return ErrClosed
			}
		case <-late:
			return ErrClosed
		}
	}
}

// stream carries a connection between a program on the server and this
// machine's clipboard.
func (c *client) stream(t wire.Type, b []byte) {
	if len(b) < 4 {
		return
	}
	id := binary.BigEndian.Uint32(b)
	s := c.streams[id]
	switch {
	case t == wire.Open:
		var err error
		if c.Clip == nil {
			err = errors.New("no clipboard")
		} else {
			s, err = c.Clip()
		}
		if err != nil {
			c.send(wire.Close, b[:4])
			return
		}
		c.streams[id] = s
		conn := c.conn
		go wire.Pump(s, conn, id)
	case s == nil:
	case t == wire.Data:
		_, _ = s.Write(b[4:])
	case t == wire.Close:
		wire.CloseWrite(s)
		delete(c.streams, id)
	}
}

func (c *client) hint(b []byte) {
	const start, end = len("\x1b]7600;"), len("\x1b\\")
	if !c.NoPredict && len(b) > 16+start+end {
		least, most, seq, _ := wire.Event(b)
		if kind, h, err := leh.Parse(string(seq[start : len(seq)-end])); err == nil && kind == leh.KindHint {
			c.over.hint(h, least, most)
			return
		}
	}
	c.over.off()
	c.over.engine.Off()
}

// show writes out, which already ends any drawn prediction, and then the
// current prediction, as one update if out is whole: it must not be cut into
// when it goes on with a sequence.
func (c *client) show(out []byte, whole bool) {
	b := c.over.erase(nil)
	b = append(b, out...)
	n := len(b)
	b = c.over.draw(b)
	if len(b) == 0 {
		return
	}
	if (len(b) > n || n > len(out)) && whole && !c.screen.Held() && c.screen.CanOverlay() {
		b = append(append([]byte("\x1b[?2026h"), b...), "\x1b[?2026l"...)
	}
	_, _ = c.Out.Write(b)
}
