// Package server runs a program in a pty and keeps the session while clients
// come and go.
package server

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/bry-guy/ghossh/internal/synth"
	"github.com/bry-guy/ghossh/internal/vt"
	"github.com/bry-guy/ghossh/internal/wire"
	"github.com/bry-guy/ghossh/leh"
)

const (
	logLimit = 4 << 20
	// window is how much output may be on its way before the program has to
	// wait. More is faster on a long fast link; less makes Ctrl-C act sooner.
	window = 512 << 10
	// silence is how long a client may say nothing. It pings much more often.
	silence = 15 * time.Second
)

type event struct {
	typ  wire.Type
	data []byte // delivered, then the payload
}

// Session is one program in a pty.
type Session struct {
	ID string

	pty *os.File
	cmd *exec.Cmd

	mu      sync.Mutex
	changed *sync.Cond
	screen  *vt.Screen

	// Events the client may still need. log[0] has sequence number first.
	log      []event
	first    uint64
	logBytes int
	acked    uint64 // events before this are on the user's screen
	inFlight int    // bytes in the log after that
	done     bool

	// Input is written to the pty by one goroutine, so that a program that
	// doesn't read can't block its own output.
	accepted  uint64 // client bytes taken
	delivered uint64 // client bytes written to the pty
	given     uint64 // and those that are being written
	gave      []gift // what was given less than busyTime ago
	old       uint64 // all before that
	items     []input

	// What had been delivered a while ago. A hint that has not counted it by
	// now comes from a program whose count is off (spec 3.2).
	settled   uint64
	settledAt time.Time
	pending   uint64

	// Output that comes after a hint and before the next is held a moment, so
	// that a frame and its hint reach the client together.
	hinted bool
	hold   time.Time
	waited bool // hold was made longer for a frame that looks half drawn
	fresh  bool // the last read had a hint, so what follows it ends its frame

	// synth makes hints while the program in the foreground sends none.
	synth     *synth.Synth
	noGuess   bool // the user doesn't want them
	lastInput time.Time
	native    int  // process group that sends its own hints; 0 for none
	uncounted bool // and its last hint had no count

	marked bool
	mark   uint64 // client bytes accepted before the reply to "?"

	client  io.ReadWriteCloser
	owner   string        // the window that has the session
	hungUp  chan struct{} // closed when its user closed it
	closed  sync.Once
	left    time.Time // when the last client went
	streams map[uint32]net.Conn
	lastID  uint32
	split   Splitter
}

// gift is input that the program may not have handled yet.
type gift struct {
	to uint64
	at time.Time
}

type input struct {
	b    []byte
	ours bool // not from the client, so not counted
}

// Start runs argv in a new pty.
func Start(id string, argv, env []string, cols, rows int) (*Session, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), env...)
	if !hasTerminfo(lookup(cmd.Env, "TERM", "")) {
		cmd.Env = append(cmd.Env, "TERM=xterm-256color")
	}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	screen, err := vt.New(cols, rows)
	if err != nil {
		f.Close()
		return nil, err
	}
	s := &Session{ID: id, pty: f, cmd: cmd, screen: screen, hungUp: make(chan struct{})}
	s.synth = synth.New(screen, synth.OpenPrompts(promptsFile()), s.program)
	s.changed = sync.NewCond(&s.mu)
	go s.readPty()
	go s.writePty()
	return s, nil
}

// Wait returns when the program has ended.
func (s *Session) Wait() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for !s.done {
		s.changed.Wait()
	}
}

func (s *Session) add(t wire.Type, payload []byte) {
	data := binary.BigEndian.AppendUint64(make([]byte, 0, 8+len(payload)), s.delivered)
	data = append(data, payload...)
	s.log = append(s.log, event{t, data})
	s.logBytes += len(data)
	s.inFlight += len(data)
	for s.logBytes > logLimit && len(s.log) > 1 {
		s.logBytes -= len(s.log[0].data)
		s.log = s.log[1:]
		s.first++
	}
	s.changed.Broadcast()
}

// ack notes that the client has shown events before seq. The lock is held.
func (s *Session) ack(seq uint64) {
	for s.acked = max(s.acked, s.first); s.acked < seq && s.acked < s.first+uint64(len(s.log)); s.acked++ {
		s.inFlight -= len(s.log[s.acked-s.first].data)
	}
	s.changed.Broadcast()
}

func (s *Session) readPty() {
	buf := make([]byte, 64<<10)
	for {
		s.mu.Lock()
		for s.client != nil && s.inFlight > window {
			s.changed.Wait()
		}
		s.mu.Unlock()
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.mu.Lock()
			s.fresh = false
			s.split.Split(buf[:n], func(b []byte) {
				s.screen.Write(b)
				s.add(wire.Output, b)
				if s.hinted && !s.fresh && s.hold.IsZero() {
					s.hold = time.Now().Add(holdTime)
					time.AfterFunc(holdTime, s.wake)
				}
			}, s.osc)
			s.look()
			s.mu.Unlock()
		}
		if err != nil {
			break
		}
	}
	code := 0
	if err := s.cmd.Wait(); err != nil {
		code = 1
		var e *exec.ExitError
		if errors.As(err, &e) {
			code = e.ExitCode()
			if ws, ok := e.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
				code = 128 + int(ws.Signal())
			}
		}
	}
	s.mu.Lock()
	b, _ := json.Marshal(wire.ExitMsg{Code: code})
	s.add(wire.Exit, b)
	s.done = true
	s.changed.Broadcast()
	s.mu.Unlock()
	s.pty.Close()
}

// look asks synth about the screen. The lock is held.
func (s *Session) look() (v synth.Verdict) {
	if s.secret() { // even if the program sends hints: it may have left one behind
		s.synth.Forget()
		s.unhint()
		return synth.None
	}
	if s.screen.Held() || s.isNative() {
		return synth.None
	}
	if s.noGuess {
		s.synth.Forget()
		s.unhint()
		return synth.None
	}
	h, v := s.synth.Look(time.Now())
	switch v {
	case synth.Hint:
		s.hold, s.hinted = time.Time{}, true
		s.addHint(h)
	case synth.Wrong:
		s.unhint()
	case synth.Wait:
		if s.hinted && !s.waited { // the rest of the frame is likely on its way
			s.waited, s.hold = true, time.Now().Add(waitTime)
			time.AfterFunc(waitTime, s.wake)
		}
		time.AfterFunc(synth.GiveUp, s.lookAgain)
		return v
	}
	s.waited = false
	return v
}

func (s *Session) lookAgain() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done && time.Since(s.lastInput) >= synth.GiveUp {
		if s.look() == synth.Wrong {
			s.look() // for a prompt
		}
		s.changed.Broadcast()
	}
}

func (s *Session) unhint() {
	if s.hinted {
		s.hold, s.hinted = time.Time{}, false
		s.add(wire.Hint, nil)
	}
}

// isNative reports whether the foreground program sends its own hints.
func (s *Session) isNative() bool {
	if s.native == 0 {
		return false
	}
	if g, err := unix.IoctlGetInt(int(s.pty.Fd()), unix.TIOCGPGRP); err == nil && g != s.native {
		s.native, s.marked = 0, false
		s.synth.Forget()
		s.unhint()
		return false
	}
	return true
}

// program is the name of the program in the foreground.
func (s *Session) program() string {
	g, err := unix.IoctlGetInt(int(s.pty.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return ""
	}
	return processName(g)
}

func promptsFile() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "ghossh", "prompts")
}

// secret reports whether the program reads a line without showing it.
func (s *Session) secret() bool {
	t, err := getTermios(int(s.pty.Fd()))
	return err == nil && t.Lflag&unix.ECHO == 0 && t.Lflag&unix.ICANON != 0
}

// LineMode says that the terminal collects and echoes lines by itself: no
// program such as an editor, or ssh, has taken over its input.
func LineMode(tty *os.File) bool {
	t, err := getTermios(int(tty.Fd()))
	return err == nil && t.Lflag&unix.ICANON != 0
}

const (
	settleTime = time.Second
	holdTime   = 8 * time.Millisecond
	waitTime   = 40 * time.Millisecond

	ignoredTime = 500 * time.Millisecond
	// busyTime is how long a program may take to handle a key and draw.
	busyTime = 200 * time.Millisecond
)

func (s *Session) wake() {
	s.mu.Lock()
	s.changed.Broadcast()
	s.mu.Unlock()
}

// settle moves settled up to what was delivered at least settleTime ago. The
// lock is held.
func (s *Session) settle() {
	if now := time.Now(); now.Sub(s.settledAt) > settleTime {
		s.settled, s.pending, s.settledAt = s.pending, s.delivered, now
	}
}

// osc handles one OSC 7600 from the program. The lock is held.
func (s *Session) osc(body string) {
	kind, h, err := leh.Parse(body)
	if err != nil {
		return
	}
	s.hold = time.Time{}
	s.hinted = kind == leh.KindHint
	s.fresh, s.uncounted = s.hinted, false
	switch kind {
	case leh.KindAsk:
		s.items = append(s.items, input{[]byte(leh.Reply), true})
		s.marked, s.mark = true, s.accepted
		s.native, _ = unix.IoctlGetInt(int(s.pty.Fd()), unix.TIOCGPGRP)
		s.add(wire.Hint, nil)
		s.changed.Broadcast()
	case leh.KindOff:
		s.add(wire.Hint, nil)
	case leh.KindHint:
		if !s.marked {
			return
		}
		s.settle()
		if h.HasN {
			h.N += s.mark
			if h.N > s.accepted || h.N < s.settled {
				h.N, h.HasN = 0, false // the count is off; don't trust it
			}
		}
		s.uncounted = !h.HasN
		s.addHint(h)
	}
}

// age moves what was given long enough ago from gave to old. The lock is held.
func (s *Session) age() {
	for len(s.gave) > 0 && time.Since(s.gave[0].at) >= busyTime {
		s.old, s.gave = s.gave[0].to, s.gave[1:]
	}
}

// addHint sends a hint with the input that its frame may show: all until
// least, and nothing after most. The lock is held.
func (s *Session) addHint(h leh.Hint) {
	s.age()
	s.add(wire.Hint, slices.Concat(wire.U64(s.old), wire.U64(s.given), []byte(h.String())))
}

// ignored settles input that a program without a count gave no frame for. The
// time is long, because a busy program's typing would vanish and come back.
func (s *Session) ignored() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.done && s.native != 0 && s.uncounted && time.Since(s.lastInput) >= ignoredTime {
		s.add(wire.Settled, nil)
	}
}

func (s *Session) writePty() {
	for {
		s.mu.Lock()
		for len(s.items) == 0 && !s.done {
			s.changed.Wait()
		}
		if s.done {
			s.mu.Unlock()
			return
		}
		in := s.items[0]
		s.items = s.items[1:]
		if !in.ours {
			s.synth.Input(in.b) // before the program can answer
			s.lastInput = time.Now()
			s.given += uint64(len(in.b))
			s.age()
			s.gave = append(s.gave, gift{s.given, s.lastInput})
			if s.synth.Stopped() { // the program may not answer at all
				time.AfterFunc(synth.GiveUp+10*time.Millisecond, s.lookAgain)
			}
		}
		s.mu.Unlock()
		if _, err := s.pty.Write(in.b); err != nil {
			return
		}
		if !in.ours {
			s.mu.Lock()
			s.delivered += uint64(len(in.b))
			if s.native != 0 && s.uncounted {
				time.AfterFunc(ignoredTime+10*time.Millisecond, s.ignored)
			}
			s.mu.Unlock()
		}
	}
}

func (s *Session) input(off uint64, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if off > s.accepted {
		return errors.New("server: gap in input")
	}
	seen := s.accepted - off
	if seen >= uint64(len(b)) {
		return nil
	}
	b = b[seen:]
	s.items = append(s.items, input{b, false})
	s.accepted += uint64(len(b))
	s.changed.Broadcast()
	return nil
}

func (s *Session) resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, r := s.screen.Size(); c == cols && r == rows || cols < 1 || rows < 1 {
		return
	}
	_ = s.screen.Resize(cols, rows)
	_ = pty.Setsize(s.pty, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
}

// Serve talks to one client until it goes away or the program ends. A new
// client replaces the one before.
func (s *Session) Serve(conn io.ReadWriteCloser, h wire.HelloMsg) error {
	defer conn.Close()
	s.mu.Lock()
	if h.Again && h.Client != s.owner {
		s.mu.Unlock()
		return errors.Join(errTaken, wire.WriteJSON(conn, wire.Welcome, wire.WelcomeMsg{Err: errTaken.Error(), Taken: true}))
	}
	s.owner, s.noGuess = h.Client, h.NoGuess
	s.mu.Unlock()
	s.resize(h.Cols, h.Rows)

	s.mu.Lock()
	if old := s.client; old != nil {
		// It may be dead, so don't wait for it.
		time.AfterFunc(time.Second, func() { old.Close() })
		go func() {
			_ = wire.Write(old, wire.Taken)
			old.Close()
		}()
	}
	s.dropStreams()
	conn = &lockedConn{ReadWriteCloser: conn}
	s.client = conn
	defer func() {
		s.mu.Lock()
		if s.client == conn {
			s.client, s.left = nil, time.Now()
			s.dropStreams()
			s.changed.Broadcast()
		}
		s.mu.Unlock()
	}()
	next := h.Seq
	var snapshot []byte
	// A new client in an old session gets the screen, not the old output:
	// its terminal would answer old queries again.
	if h.Session != "" && h.Seq == 0 || next < s.first || next > s.first+uint64(len(s.log)) {
		b, err := s.screen.Snapshot()
		if err != nil {
			s.mu.Unlock()
			return err
		}
		snapshot = append([]byte("\x1b[!p\x1b[H\x1b[2J"), b...)
		next = s.first + uint64(len(s.log))
	}
	s.acked, s.inFlight = next, 0
	for _, e := range s.log[next-s.first:] {
		s.inFlight += len(e.data)
	}
	welcome := wire.WelcomeMsg{V: wire.Version, Session: s.ID, In: s.accepted}
	delivered := s.delivered
	// Before the lock goes, so that no stream frame can come first.
	err := wire.WriteJSON(conn, wire.Welcome, welcome)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	write := func(t wire.Type, parts ...[]byte) error { return wire.Write(conn, t, parts...) }
	if snapshot != nil {
		if err := write(wire.Output, wire.U64(next-1), wire.U64(delivered), snapshot); err != nil {
			return err
		}
	}

	quiet := time.AfterFunc(silence, func() { conn.Close() })
	defer quiet.Stop()
	gone := make(chan struct{})
	go func() {
		defer func() {
			close(gone)
			s.mu.Lock()
			s.changed.Broadcast()
			s.mu.Unlock()
		}()
		for {
			t, b, err := wire.Read(conn)
			if err != nil {
				return
			}
			quiet.Reset(silence)
			switch t {
			case wire.Ack:
				if len(b) == 8 {
					s.mu.Lock()
					s.ack(binary.BigEndian.Uint64(b))
					s.mu.Unlock()
				}
			case wire.Input:
				if len(b) < 8 || s.input(binary.BigEndian.Uint64(b), b[8:]) != nil {
					return
				}
			case wire.Resize:
				if len(b) == 4 {
					s.resize(int(binary.BigEndian.Uint16(b)), int(binary.BigEndian.Uint16(b[2:])))
				}
			case wire.Data, wire.Close:
				s.stream(t, b)
			case wire.Hangup:
				s.mu.Lock()
				ours := s.client == conn
				s.mu.Unlock()
				if ours {
					_ = write(wire.Hangup)
					s.closed.Do(func() { close(s.hungUp) })
				}
				return
			case wire.Ping:
				if write(wire.Pong, b) != nil {
					return
				}
			}
		}
	}()

	for {
		s.mu.Lock()
		for (next == s.first+uint64(len(s.log)) || time.Now().Before(s.hold)) && !s.done && !isClosed(gone) {
			s.changed.Wait()
		}
		s.hold = time.Time{}
		if isClosed(gone) {
			s.mu.Unlock()
			return io.ErrClosedPipe
		}
		if next < s.first { // the client is too slow for the log
			s.mu.Unlock()
			return errors.New("server: client fell behind")
		}
		batch := s.log[next-s.first:]
		batch = batch[:len(batch):len(batch)]
		s.mu.Unlock()
		for i, e := range batch {
			t := e.typ
			if i < len(batch)-1 {
				t |= wire.More
			}
			if err := write(t, wire.U64(next), e.data); err != nil {
				return err
			}
			next++
			if e.typ == wire.Exit {
				return s.delivery(next, gone)
			}
		}
	}
}

// delivery waits until the client has shown everything before seq.
func (s *Session) delivery(seq uint64, gone chan struct{}) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for s.acked < seq {
		if isClosed(gone) {
			return io.ErrClosedPipe
		}
		s.changed.Wait()
	}
	return nil
}

// lockedConn lets several goroutines write whole frames.
type lockedConn struct {
	io.ReadWriteCloser
	mu sync.Mutex
}

func (c *lockedConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ReadWriteCloser.Write(b)
}

// Abandoned reports whether nobody has been here for a long time, and only a
// shell waits at its prompt.
func (s *Session) Abandoned(after time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil || s.done || time.Since(s.left) < after {
		return false
	}
	g, err := unix.IoctlGetInt(int(s.pty.Fd()), unix.TIOCGPGRP)
	return err == nil && g == s.cmd.Process.Pid && synth.IsShell(processName(g))
}

// Hangup tells the program that its terminal is gone.
func (s *Session) Hangup() { _ = s.cmd.Process.Signal(syscall.SIGHUP) }

// Forward carries connections to l to the user's machine.
func (s *Session) Forward(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		s.mu.Lock()
		conn := s.client
		if conn == nil {
			s.mu.Unlock()
			c.Close()
			continue
		}
		s.lastID++
		id := s.lastID
		if s.streams == nil {
			s.streams = map[uint32]net.Conn{}
		}
		s.streams[id] = c
		s.mu.Unlock()
		go func() {
			if wire.Write(conn, wire.Open, binary.BigEndian.AppendUint32(nil, id)) == nil {
				wire.Pump(c, conn, id)
			}
		}()
	}
}

func (s *Session) stream(t wire.Type, b []byte) {
	if len(b) < 4 {
		return
	}
	id := binary.BigEndian.Uint32(b)
	s.mu.Lock()
	c := s.streams[id]
	if t == wire.Close {
		delete(s.streams, id)
	}
	s.mu.Unlock()
	switch {
	case c == nil:
	case t == wire.Data:
		_, _ = c.Write(b[4:])
	default:
		c.Close()
	}
}

func (s *Session) dropStreams() {
	for id, c := range s.streams {
		c.Close()
		delete(s.streams, id)
	}
}

var errTaken = errors.New("the session was opened in another window")

func isClosed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

// ScreenText is what the program has drawn, as text.
func (s *Session) ScreenText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.screen.Text()
}
