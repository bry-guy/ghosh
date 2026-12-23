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
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/bry-guy/ghosh/internal/client"
	"github.com/bry-guy/ghosh/internal/clip"
	"github.com/bry-guy/ghosh/internal/lag"
	"github.com/bry-guy/ghosh/internal/server"
	"github.com/bry-guy/ghosh/internal/sshlink"
	"github.com/bry-guy/ghosh/internal/wire"
)

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ghosh:", err)
	}
	os.Exit(code)
}

const usage = `ghosh is ssh with typing that feels local, and sessions that survive the network.

  ghosh [user@]host [command...]   start a session
  ghosh -r [user@]host [id]        go back to one (the only one, without id)
  ghosh -l [user@]host             list sessions
  ghosh -local [command...]        try it on this machine, with -lag 200ms

Closing the window leaves the session running. If the host can't be reached,
Enter ~ . gives up, as in ssh.

`

func run() (int, error) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "_relay":
			if len(os.Args) > 2 && os.Args[2] != sshlink.Build() {
				return sshlink.OtherBuild, nil
			}
			return done(server.Relay(stdio{os.Stdin, os.Stdout}))
		case "_list":
			for _, id := range server.List() {
				fmt.Println(id)
			}
			return 0, nil
		case "_session":
			if len(os.Args) != 3 {
				return 2, errors.New("want an id")
			}
			return done(server.Daemon(os.Args[2]))
		}
	}
	var (
		link      lag.Link
		ssh       = flag.String("ssh", "ssh", "ssh `command`, for options that are not in ~/.ssh/config")
		resume    = flag.Bool("r", false, "go back to a session")
		list      = flag.Bool("l", false, "list sessions")
		local     = flag.Bool("local", false, "run the program on this machine")
		noPredict = flag.Bool("no-predict", false, "show only what the program has drawn")
	)
	flag.DurationVar(&link.RTT, "lag", 0, "with -local: round trip to simulate")
	flag.DurationVar(&link.Jitter, "jitter", 0, "with -local: extra delay, up to this much each way")
	flag.Float64Var(&link.Loss, "loss", 0, "with -local: chance that a packet is lost")
	flag.Usage = func() {
		fmt.Fprint(os.Stderr, usage)
		flag.PrintDefaults()
	}
	flag.Parse()
	args := flag.Args()

	cfg := client.Config{NoPredict: *noPredict, Clip: clip.Dialer(), Env: environ()}
	if *local {
		if cfg.Cmd = args; len(args) == 0 {
			cfg.Cmd = []string{shell()}
		}
		cfg.Dial = dialLocal(link)
		return attach(cfg)
	}
	if len(args) == 0 {
		flag.Usage()
		return 2, nil
	}
	host := &sshlink.Host{SSH: strings.Fields(*ssh), Name: args[0]}
	args = args[1:]
	switch {
	case *list:
		ids, err := host.List()
		for _, id := range ids {
			fmt.Println(id)
		}
		return done(err)
	case *resume && len(args) > 0:
		cfg.Session = args[0]
	case *resume:
		ids, err := host.List()
		if err != nil {
			return 1, err
		}
		if len(ids) != 1 {
			return 1, fmt.Errorf("%s has %d sessions\n%s", host.Name, len(ids), strings.Join(ids, "\n"))
		}
		cfg.Session, _, _ = strings.Cut(ids[0], " ")
	default:
		cfg.Cmd = args
	}
	cfg.Dial = host.Dial
	return attach(cfg)
}

func done(err error) (int, error) {
	if err != nil {
		return 1, err
	}
	return 0, nil
}

type stdio struct {
	io.Reader
	io.Writer
}

// environ is what the program should know about the user's terminal.
func environ() []string {
	var env []string
	for _, k := range []string{"TERM", "COLORTERM", "TERM_PROGRAM", "TERM_PROGRAM_VERSION", "LANG", "LC_ALL", "LC_CTYPE"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// attach runs a session in the user's terminal.
func attach(cfg client.Config) (int, error) {
	fd := int(os.Stdin.Fd())
	cols, rows, err := term.GetSize(fd)
	if err != nil {
		return 2, errors.New("stdin is not a terminal")
	}
	if cols < 1 || rows < 1 {
		cols, rows = 80, 24
	}
	resized := make(chan client.Size, 1)
	winch := make(chan os.Signal, 1)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			if c, r, err := term.GetSize(fd); err == nil && c > 0 && r > 0 {
				resized <- client.Size{Cols: c, Rows: r}
			}
		}
	}()
	cfg.In, cfg.Out, cfg.Resize = os.Stdin, os.Stdout, resized
	cfg.Size = client.Size{Cols: cols, Rows: rows}
	// ssh may ask for a password first, so go raw only once connected.
	var old *term.State
	cfg.Ready = func() { old, _ = term.MakeRaw(fd) }
	code, err := client.Run(cfg)
	if old != nil {
		_ = term.Restore(fd, old)
	}
	if errors.Is(err, client.ErrLeft) {
		fmt.Print(reset)
	}
	return code, err
}

// reset undoes the modes a program may have left on: mouse, paste, focus,
// keyboard protocols, alternate screen, hidden cursor, colors.
const reset = "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?2004l\x1b[?1004l\x1b[>4;0m\x1b[<9u\x1b[?2026l\x1b[?1049l\x1b[?25h\x1b[m\r\n"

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
