// Command ghosh is ssh with typing that feels local.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/bry-guy/ghosh/internal/client"
	"github.com/bry-guy/ghosh/internal/lag"
	"github.com/bry-guy/ghosh/internal/server"
	"github.com/bry-guy/ghosh/internal/wire"
)

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ghosh:", err)
	}
	os.Exit(code)
}

func run() (int, error) {
	var (
		link      lag.Link
		local     = flag.Bool("local", false, "run the program on this machine, to try things out")
		noPredict = flag.Bool("no-predict", false, "show only what the program has drawn")
	)
	flag.DurationVar(&link.RTT, "lag", 0, "with -local: round trip to simulate")
	flag.DurationVar(&link.Jitter, "jitter", 0, "with -local: extra delay, up to this much each way")
	flag.Float64Var(&link.Loss, "loss", 0, "with -local: chance that a packet is lost")
	flag.Parse()
	if !*local {
		return 2, errors.New("only -local works so far: ghosh -local -lag 200ms -- nvim")
	}

	cmd := flag.Args()
	if len(cmd) == 0 {
		cmd = []string{shell()}
	}
	fd := int(os.Stdin.Fd())
	cols, rows, err := term.GetSize(fd)
	if err != nil {
		return 2, errors.New("stdin is not a terminal")
	}
	old, err := term.MakeRaw(fd)
	if err != nil {
		return 1, err
	}
	defer term.Restore(fd, old)

	resized := make(chan client.Size, 1)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			if c, r, err := term.GetSize(fd); err == nil {
				resized <- client.Size{Cols: c, Rows: r}
			}
		}
	}()
	return client.Run(client.Config{
		In: os.Stdin, Out: os.Stdout, Size: client.Size{Cols: cols, Rows: rows}, Resize: resized,
		Dial: dialLocal(link), Cmd: cmd, NoPredict: *noPredict,
	})
}

func shell() string {
	if s := os.Getenv("SHELL"); s != "" {
		return s
	}
	return "/bin/sh"
}

// dialLocal serves a session in this process over a simulated link.
func dialLocal(link lag.Link) func() (io.ReadWriteCloser, error) {
	return func() (io.ReadWriteCloser, error) {
		near, far := link.Pipe()
		go func() {
			t, b, err := wire.Read(far)
			var h wire.HelloMsg
			if err != nil || t != wire.Hello || json.Unmarshal(b, &h) != nil {
				far.Close()
				return
			}
			s, err := server.Start(fmt.Sprint(time.Now().UnixNano()), h.Cmd, h.Env, h.Cols, h.Rows)
			if err != nil {
				_ = wire.WriteJSON(far, wire.Welcome, wire.WelcomeMsg{Err: err.Error()})
				far.Close()
				return
			}
			_ = s.Serve(far, h)
		}()
		return near, nil
	}
}
