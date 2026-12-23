// Package leh reads and writes Local Echo Hints (OSC 7600), the protocol in
// spec/local-echo-hints.md. It has no dependencies.
package leh

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	Code    = 7600
	Version = 1

	// Ask is what a program writes to ask for support and mark its input.
	Ask = "\x1b]7600;?\x1b\\"
	// Reply is the terminal's answer. Input is counted from its last byte.
	Reply = "\x1b]7600;v=1\x1b\\"
	// Off ends hints.
	Off = "\x1b]7600;-\x1b\\"

	maxBody = 1024
)

// Ops is the set of edits a hint allows.
type Ops uint8

const (
	Insert Ops = 1 << iota
	Backspace
	Delete
	Move
	Ends
	Replace

	DefaultOps = Insert | Backspace | Move
)

const opLetters = "ibdmer"

func (o Ops) String() string {
	var b strings.Builder
	for i := range len(opLetters) {
		if o&(1<<i) != 0 {
			b.WriteByte(opLetters[i])
		}
	}
	return b.String()
}

// Caret is how the program shows its caret.
type Caret byte

const (
	CaretTerminal Caret = 't'
	CaretReverse  Caret = 'r'
)

// Hint describes the text field in the frame it ends.
type Hint struct {
	// N is the count of input bytes the frame shows; HasN is false if the
	// program can't count.
	N    uint64
	HasN bool
	// Before and After are the text cells either side of the caret.
	Before, After int
	// Room is the cells from the caret to the end of the field.
	Room  int
	Ops   Ops
	Not   string // characters that are not plain inserts
	Caret Caret
}

// Kind is what an OSC 7600 body is.
type Kind int

const (
	KindAsk Kind = iota
	KindReply
	KindHint
	KindOff
)

var errInvalid = errors.New("leh: invalid sequence")

// Parse reads the body of an OSC 7600, without "7600;" and the terminator.
func Parse(body string) (Kind, Hint, error) {
	h := Hint{Ops: DefaultOps, Caret: CaretTerminal}
	if len(body) > maxBody {
		return 0, h, errInvalid
	}
	switch body {
	case "?":
		return KindAsk, h, nil
	case "-":
		return KindOff, h, nil
	}
	reply, room := false, false
	for pair := range strings.SplitSeq(body, ":") {
		k, v, ok := strings.Cut(pair, "=")
		if !ok || k == "" {
			return 0, h, errInvalid
		}
		var err error
		switch k {
		case "v":
			_, err = number(v)
			reply = true
		case "n":
			h.N, err = number(v)
			h.HasN = true
		case "b":
			h.Before, err = cells(v)
		case "a":
			h.After, err = cells(v)
		case "w":
			h.Room, err = cells(v)
			room = true
		case "o":
			h.Ops = 0
			for i := range len(v) {
				// Unknown ops are keys this version can't predict.
				if at := strings.IndexByte(opLetters, v[i]); at >= 0 {
					h.Ops |= 1 << at
				}
			}
			if h.Ops&Insert != 0 && h.Ops&Replace != 0 {
				err = errInvalid
			}
		case "x":
			var b []byte
			b, err = base64.StdEncoding.DecodeString(v)
			if err == nil && !utf8.Valid(b) {
				err = errInvalid
			}
			h.Not = string(b)
		case "c":
			if v != "t" && v != "r" {
				err = errInvalid
			} else {
				h.Caret = Caret(v[0])
			}
		}
		if err != nil {
			return 0, h, errInvalid
		}
	}
	switch {
	case reply:
		return KindReply, h, nil
	case !room:
		return 0, h, errInvalid
	}
	return KindHint, h, nil
}

func number(s string) (uint64, error) {
	if s == "" || len(s) > 18 || s[0] == '+' {
		return 0, errInvalid
	}
	return strconv.ParseUint(s, 10, 64)
}

func cells(s string) (int, error) {
	n, err := number(s)
	if err != nil || n > 65535 {
		return 0, errInvalid
	}
	return int(n), nil
}

// String is the full sequence for h.
func (h Hint) String() string {
	b := make([]byte, 0, 64)
	b = append(b, "\x1b]7600;"...)
	if h.HasN {
		b = append(b, "n="...)
		b = strconv.AppendUint(b, h.N, 10)
		b = append(b, ':')
	}
	b = append(b, "b="...)
	b = strconv.AppendInt(b, int64(h.Before), 10)
	b = append(b, ":a="...)
	b = strconv.AppendInt(b, int64(h.After), 10)
	b = append(b, ":w="...)
	b = strconv.AppendInt(b, int64(h.Room), 10)
	if h.Ops != DefaultOps {
		b = append(b, ":o="...)
		b = append(b, h.Ops.String()...)
	}
	if h.Not != "" {
		b = append(b, ":x="...)
		b = base64.StdEncoding.AppendEncode(b, []byte(h.Not))
	}
	if h.Caret == CaretReverse {
		b = append(b, ":c=r"...)
	}
	return string(append(b, "\x1b\\"...))
}
