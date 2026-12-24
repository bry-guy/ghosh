// Package clip serves this machine's clipboard and browser to programs in a
// session, with orangeade's protocol.
package clip

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/bry-guy/orangeade/server"
)

// Dialer returns a function that connects to the clipboard. It uses the
// orangeade server that is already running here, or else runs one of its own.
func Dialer() func() (net.Conn, error) {
	var once sync.Once
	var own string
	return func() (net.Conn, error) {
		shared := os.Getenv("ORANGEADE_SOCKET")
		if shared == "" {
			shared = "/tmp/orangeade.sock"
		}
		if c, err := net.Dial("unix", shared); err == nil {
			return c, nil
		}
		once.Do(func() {
			dir, err := os.MkdirTemp("", "ghossh")
			if err != nil {
				return
			}
			own = filepath.Join(dir, "clip")
			go func() { _ = server.New(server.Config{SocketFile: own}).ListenAndServe(context.Background()) }()
		})
		var c net.Conn
		var err error
		for range 50 {
			if c, err = net.Dial("unix", own); err == nil {
				return c, nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		return nil, err
	}
}
