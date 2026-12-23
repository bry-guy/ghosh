package wire

import (
	"encoding/binary"
	"io"
	"net"
)

// Pump sends what it reads from s as Data frames, then a Close. Chunks are
// small so that keys can go between them; w must be safe for concurrent
// frame-sized writes.
func Pump(s net.Conn, w io.Writer, id uint32) {
	defer s.Close()
	head := binary.BigEndian.AppendUint32(nil, id)
	b := make([]byte, 16<<10)
	for {
		n, err := s.Read(b)
		if n > 0 && Write(w, Data, head, b[:n]) != nil {
			return
		}
		if err != nil {
			_ = Write(w, Close, head)
			return
		}
	}
}

// CloseWrite tells the other end of s that no more is coming.
func CloseWrite(s net.Conn) {
	if u, ok := s.(interface{ CloseWrite() error }); ok {
		_ = u.CloseWrite()
		return
	}
	_ = s.Close()
}
