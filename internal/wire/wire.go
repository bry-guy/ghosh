// Package wire is the framing between ghossh's client and server. It runs over
// any ordered byte stream.
package wire

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
)

type Type byte

const (
	// Client to server.
	Hello  Type = 'H' // JSON HelloMsg, first
	Input  Type = 'I' // u64 offset, bytes
	Resize Type = 'R' // u16 cols, u16 rows
	Ack    Type = 'A' // u64 seq: events before it are on the user's screen

	// Server to client.
	Welcome Type = 'W' // JSON WelcomeMsg, first
	Output  Type = 'O' // u64 seq, u64 delivered, bytes
	Hint    Type = 'L' // u64 seq, u64 delivered, u64 least, u64 most, sequence; or no more, to end hints
	Settled Type = 'S' // u64 seq, u64 delivered: that input has had its effect
	Exit    Type = 'X' // u64 seq, u64 delivered, JSON ExitMsg

	// Either way: connections to the clipboard socket. u32 id, then bytes.
	Open  Type = 'o' // server to client
	Data  Type = 'd'
	Close Type = 'c'

	// The session was opened in another window. Server to client.
	Taken Type = 'T'

	// The user closed the window: end the session. The server answers with
	// the same.
	Hangup Type = 'U'

	// Either way.
	Ping Type = 'P' // echoed back as Pong
	Pong Type = 'Q'
)

// More marks an event that belongs with the next one. The client shows a group
// at once.
const More Type = 0x80

const Version = 1

type HelloMsg struct {
	V          int    `json:"v"`
	Session    string `json:"session,omitempty"` // resume this one
	Seq        uint64 `json:"seq,omitempty"`     // next seq wanted
	Client     string `json:"client,omitempty"`  // the same for every connection of a window
	Again      bool   `json:"again,omitempty"`   // reconnecting, not opening
	NoGuess    bool   `json:"noguess,omitempty"` // only the program's own hints
	Cols, Rows int
	Cmd        []string `json:"cmd,omitempty"`
	Env        []string `json:"env,omitempty"`
}

type WelcomeMsg struct {
	V       int    `json:"v"`
	Session string `json:"session"`
	In      uint64 `json:"in"` // input accepted so far
	Err     string `json:"err,omitempty"`
	Taken   bool   `json:"taken,omitempty"` // Err is that another window has it
}

type ExitMsg struct {
	Code int `json:"code"`
}

// Magic comes before the server's first frame. What a login shell prints
// before it is skipped.
const Magic = "\x00ghossh1\n"

const maxFrame = 16 << 20

// Write sends one frame in a single Write call.
func Write(w io.Writer, t Type, parts ...[]byte) error {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	b := make([]byte, 5, 5+n)
	b[0] = byte(t)
	binary.BigEndian.PutUint32(b[1:], uint32(n))
	for _, p := range parts {
		b = append(b, p...)
	}
	_, err := w.Write(b)
	return err
}

func WriteJSON(w io.Writer, t Type, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return Write(w, t, b)
}

func Read(r io.Reader) (Type, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > maxFrame {
		return 0, nil, errors.New("wire: frame too large")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return Type(h[0]), b, err
}

func U64(v uint64) []byte { return binary.BigEndian.AppendUint64(nil, v) }

// Event splits an Output, Hint or Exit payload.
func Event(b []byte) (seq, delivered uint64, rest []byte, err error) {
	if len(b) < 16 {
		return 0, 0, nil, io.ErrUnexpectedEOF
	}
	return binary.BigEndian.Uint64(b), binary.BigEndian.Uint64(b[8:]), b[16:], nil
}
