package predict

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type action uint8

const (
	actStop  action = iota // effect not known
	actNone                // no effect on the field: key release, focus, mouse move, query reply
	actText                // one printable character
	actBack                // Backspace
	actDel                 // Delete
	actLeft                //
	actRight               //
	actHome                //
	actEnd                 //
	actMore                // cut off; more bytes may complete it
)

type key struct {
	act action
	r   rune
	len int
}

// next reads one key from the start of b.
func next(b []byte) key {
	switch c := b[0]; {
	case c == 0x1b:
		return escape(b)
	case c == 0x7f:
		return key{actBack, 0, 1}
	case c < 0x20:
		return key{actStop, 0, 1}
	}
	if !utf8.FullRune(b) {
		return key{actMore, 0, len(b)}
	}
	r, n := utf8.DecodeRune(b)
	if r == utf8.RuneError || !unicode.IsPrint(r) {
		return key{actStop, 0, n}
	}
	return key{actText, r, n}
}

func escape(b []byte) key {
	if len(b) == 1 {
		return key{actMore, 0, 1}
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			if b[i] >= 0x40 && b[i] <= 0x7e {
				k := csi(string(b[2:i]), b[i])
				k.len = i + 1
				if b[i] == 'M' && i == 2 { // X10 mouse: three more bytes
					if len(b) < 6 {
						return key{actMore, 0, len(b)}
					}
					k = key{actStop, 0, 6}
				}
				return k
			}
		}
		return key{actMore, 0, len(b)}
	case 'O':
		if len(b) < 3 {
			return key{actMore, 0, len(b)}
		}
		k := csi("", b[2])
		k.len = 3
		return k
	case ']', 'P', '_', '^', 'X': // replies to queries
		for i := 2; i < len(b); i++ {
			if b[i] == 0x07 {
				return key{actNone, 0, i + 1}
			}
			if b[i] == '\\' && b[i-1] == 0x1b {
				return key{actNone, 0, i + 1}
			}
		}
		return key{actMore, 0, len(b)}
	}
	if !utf8.FullRune(b[1:]) {
		return key{actMore, 0, len(b)}
	}
	_, n := utf8.DecodeRune(b[1:])
	return key{actStop, 0, 1 + n}
}

func csi(params string, final byte) key {
	if params != "" && params[0] == '<' { // SGR mouse
		button, _, _ := strings.Cut(params[1:], ";")
		if n, err := strconv.Atoi(button); err == nil && n&32 != 0 && n&3 == 3 {
			return key{act: actNone} // motion with no button
		}
		return key{act: actStop}
	}
	if params != "" && params[0] == '?' {
		return key{act: actNone} // mode, DA1 and keyboard replies
	}
	f := strings.Split(params, ";")
	mod, event := 1, 1
	if len(f) > 1 {
		m, e, _ := strings.Cut(f[1], ":")
		if n, err := strconv.Atoi(m); err == nil {
			mod = n
		}
		if n, err := strconv.Atoi(e); err == nil {
			event = n
		}
	}
	const locks = 64 | 128 // caps and num lock
	mods := (mod - 1) &^ locks
	k := key{act: actStop}
	switch final {
	case 'I', 'O', 'R', 'n', 'c', 't':
		return key{act: actNone}
	case 'D':
		k.act = actLeft
	case 'C':
		k.act = actRight
	case 'H':
		k.act = actHome
	case 'F':
		k.act = actEnd
	case '~':
		switch f[0] {
		case "3":
			k.act = actDel
		case "1", "7":
			k.act = actHome
		case "4", "8":
			k.act = actEnd
		}
	case 'u':
		k = kitty(f, mods)
		if k.act == actText {
			mods &^= 1 // shift is in the character
		}
	}
	if event == 3 {
		return key{act: actNone}
	}
	if mods != 0 {
		return key{act: actStop}
	}
	return k
}

func kitty(f []string, mods int) key {
	code, shifted, _ := strings.Cut(f[0], ":")
	cp, err := strconv.Atoi(code)
	if err != nil {
		return key{act: actStop}
	}
	if cp == 127 {
		return key{act: actBack}
	}
	if cp >= 57441 && cp <= 57454 { // a modifier by itself
		return key{act: actNone}
	}
	if len(f) > 2 { // associated text
		if t, err := strconv.Atoi(f[2]); err == nil && unicode.IsPrint(rune(t)) {
			return key{act: actText, r: rune(t)}
		}
	}
	if mods&1 != 0 {
		shifted, _, _ = strings.Cut(shifted, ":")
		if cp, err = strconv.Atoi(shifted); err != nil {
			return key{act: actStop}
		}
	}
	if cp >= 0x20 && cp < 57344 && unicode.IsPrint(rune(cp)) {
		return key{act: actText, r: rune(cp)}
	}
	return key{act: actStop}
}
