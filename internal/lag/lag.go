// Package lag is an in-process link that behaves like TCP over a bad network:
// ordered, delayed, with stalls where a packet was lost.
package lag

import (
	"math/rand/v2"
	"net"
	"time"
)

type Link struct {
	RTT    time.Duration
	Jitter time.Duration // up to this much more, each way
	Loss   float64       // chance that a write must be sent again
}

type packet struct {
	at time.Time
	b  []byte
}

// Pipe returns the two ends of a link.
func (l Link) Pipe() (net.Conn, net.Conn) {
	a, a2 := net.Pipe()
	b, b2 := net.Pipe()
	go l.carry(a2, b2)
	go l.carry(b2, a2)
	return a, b
}

func (l Link) carry(from, to net.Conn) {
	q := make(chan packet, 4096)
	go func() {
		defer to.Close()
		for p := range q {
			time.Sleep(time.Until(p.at))
			if _, err := to.Write(p.b); err != nil {
				from.Close()
				for range q {
				}
				return
			}
		}
	}()
	defer close(q)
	var last time.Time
	for {
		b := make([]byte, 64<<10)
		n, err := from.Read(b)
		if n > 0 {
			d := l.RTT / 2
			if l.Jitter > 0 {
				d += rand.N(l.Jitter)
			}
			for l.Loss > 0 && rand.Float64() < l.Loss {
				d += max(l.RTT, 200*time.Millisecond)
			}
			at := time.Now().Add(d)
			if at.Before(last) {
				at = last // later bytes wait for lost ones
			}
			last = at
			q <- packet{at, b[:n]}
		}
		if err != nil {
			return
		}
	}
}
