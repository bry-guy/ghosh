package lag

import (
	"math/rand/v2"
	"net"
	"time"
)

// RelayTCP listens on a local port and carries connections to addr over the
// link.
func (l Link) RelayTCP(addr string) (port int, err error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	go func() {
		for {
			near, err := ln.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", addr)
			if err != nil {
				near.Close()
				continue
			}
			go l.carry(near, far)
			go l.carry(far, near)
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

// RelayUDP does the same for one UDP client. Lost packets are really lost:
// sending again is up to the program.
func (l Link) RelayUDP(addr string) (port int, err error) {
	near, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return 0, err
	}
	to, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return 0, err
	}
	far, err := net.DialUDP("udp", nil, to)
	if err != nil {
		return 0, err
	}
	pass := func(b []byte, send func([]byte)) {
		if l.Loss > 0 && rand.Float64() < l.Loss {
			return
		}
		d := l.RTT / 2
		if l.Jitter > 0 {
			d += rand.N(l.Jitter)
		}
		time.AfterFunc(d, func() { send(b) })
	}
	client := make(chan *net.UDPAddr, 1)
	go func() {
		known := false
		for {
			b := make([]byte, 64<<10)
			n, from, err := near.ReadFromUDP(b)
			if err != nil {
				return
			}
			if !known {
				known = true
				client <- from
			}
			pass(b[:n], func(b []byte) { _, _ = far.Write(b) })
		}
	}()
	go func() {
		user := <-client
		for {
			b := make([]byte, 64<<10)
			n, err := far.Read(b)
			if err != nil {
				continue // refused, before the server listens
			}
			pass(b[:n], func(b []byte) { _, _ = near.WriteToUDP(b, user) })
		}
	}()
	return near.LocalAddr().(*net.UDPAddr).Port, nil
}
