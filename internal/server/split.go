package server

import "bytes"

const (
	oscStart = "\x1b]7600;"
	maxOSC   = 4096
)

// splitter takes OSC 7600 out of a program's output.
type splitter struct{ held []byte }

// split calls out for ordinary output and osc for each body, in order. Bytes
// that may be the start of an OSC 7600 are kept for the next call.
func (s *splitter) split(p []byte, out func([]byte), osc func(string)) {
	if len(s.held) > 0 {
		p = append(s.held, p...)
		s.held = nil
	}
	emit := func(b []byte) {
		if len(b) > 0 {
			out(b)
		}
	}
	for {
		i := bytes.Index(p, []byte(oscStart))
		if i < 0 {
			break
		}
		body := p[i+len(oscStart):]
		end, skip := bytes.IndexByte(body, 0x07), 1
		if st := bytes.Index(body, []byte("\x1b\\")); st >= 0 && (end < 0 || st < end) {
			end, skip = st, 2
		}
		if end < 0 {
			if len(body) > maxOSC {
				break
			}
			emit(p[:i])
			s.held = bytes.Clone(p[i:])
			return
		}
		emit(p[:i])
		osc(string(body[:end]))
		p = body[end+skip:]
	}
	keep := 0
	for n := min(len(p), len(oscStart)-1); n > 0; n-- {
		if bytes.HasSuffix(p, []byte(oscStart[:n])) {
			keep = n
			break
		}
	}
	emit(p[:len(p)-keep])
	s.held = bytes.Clone(p[len(p)-keep:])
}
