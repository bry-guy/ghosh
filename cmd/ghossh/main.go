// Command ghossh is ssh with typing that feels local.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"github.com/bry-guy/ghossh/internal/client"
	"github.com/bry-guy/ghossh/internal/clip"
	"github.com/bry-guy/ghossh/internal/lag"
	"github.com/bry-guy/ghossh/internal/server"
	"github.com/bry-guy/ghossh/internal/sshlink"
	"github.com/bry-guy/ghossh/internal/wire"
)

func main() {
	code, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "ghossh:", err)
	}
	os.Exit(code)
}

const usage = `ghossh is ssh with typing that feels local, and sessions that survive the network.

  ghossh [ssh options] [user@]host [command]   as ssh
  ghossh --resume host [id]                    go back to a session
  ghossh --list host                           list sessions
  ghossh --local [command]                     try it on this machine, with --lag 200ms

Closing the window ends the session, as with ssh; losing the network doesn't.
With "OnWindowClose keep" in ~/.ghossh, only the program itself ends it. With
"Guess no", only programs that send hints get instant typing. While the
host can't be reached, Enter ~ . gives up. What isn't a terminal session
(pipes, -N, -W, a host that can't run ghossh) is left to ssh.

`

func run() (int, error) {
	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "_relay":
			return done(server.Relay(stdio{os.Stdin, os.Stdout}))
		case "_list":
			fmt.Print(wire.Magic)
			for _, id := range server.List() {
				fmt.Println(id)
			}
			return 0, nil
		case "_session":
			if len(args) != 2 {
				return 2, errors.New("want an id")
			}
			return done(server.Daemon(args[1]))
		}
	}

	var (
		link      lag.Link
		own       = flag.NewFlagSet("ghossh", flag.ContinueOnError)
		resume    = own.Bool("resume", false, "")
		list      = own.Bool("list", false, "")
		local     = own.Bool("local", false, "")
		version   = own.Bool("version", false, "")
		noPredict = own.Bool("no-predict", false, "show only what the program has drawn")
	)
	own.DurationVar(&link.RTT, "lag", 0, "")
	own.DurationVar(&link.Jitter, "jitter", 0, "")
	own.Float64Var(&link.Loss, "loss", 0, "")
	own.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	// Ours are the leading options with two dashes; ssh has none.
	mine := 0
	for mine < len(args) && len(args[mine]) > 2 && strings.HasPrefix(args[mine], "--") {
		switch args[mine] {
		case "--lag", "--jitter", "--loss":
			mine++
		}
		mine++
	}
	mine = min(mine, len(args))
	if err := own.Parse(args[:mine]); errors.Is(err, flag.ErrHelp) {
		return 0, nil
	} else if err != nil {
		return 2, nil
	}
	args = args[mine:]

	cfg := client.Config{NoPredict: *noPredict, Clip: clip.Dialer(), Env: environ()}
	switch {
	case *version:
		fmt.Println("ghossh", sshlink.Build())
		return 0, nil
	case *local:
		if len(args) > 0 && args[0] == "--" {
			args = args[1:]
		}
		if cfg.Cmd = args; len(args) == 0 {
			cfg.Cmd = []string{shell()}
		}
		cfg.Dial = dialLocal(link)
		return attach(cfg)
	case len(args) == 0:
		own.Usage()
		return 2, nil
	}

	ssh, err := exec.LookPath("ssh")
	if err != nil {
		return 255, err
	}
	host := &sshlink.Host{SSH: ssh, Args: sshlink.Parse(args)}
	plain := func(opts ...string) (int, error) {
		return 255, syscall.Exec(ssh, append(append([]string{"ssh"}, opts...), args...), os.Environ())
	}
	switch {
	case *list:
		ids, err := host.List()
		for _, id := range ids {
			fmt.Println(id)
		}
		return done(quiet(err))
	case *resume && len(host.Command) > 0:
		cfg.Session = host.Command[0]
	case *resume:
		ids, err := host.List()
		if err != nil {
			return 255, quiet(err)
		}
		if len(ids) != 1 {
			return 1, fmt.Errorf("%s has %d sessions; add the id of one\n%s", host.Host, len(ids), strings.Join(ids, "\n"))
		}
		cfg.Session, _, _ = strings.Cut(ids[0], " ")
	case host.Plain, !term.IsTerminal(int(os.Stdin.Fd())), !term.IsTerminal(int(os.Stdout.Fd())):
		return plain()
	default:
		cfg.Cmd = host.Command
	}
	set, err := configure(host.Host)
	if err != nil {
		return 2, err
	}
	cfg.Keep, cfg.NoGuess = set.keep, set.noGuess
	cfg.Dial = host.Dial
	cfg.Fatal = func(err error) bool { return errors.Is(err, sshlink.ErrAuth) }
	id := cfg.Session
	cfg.Ready = func(session string) { id = session }
	code, err := attach(cfg)
	switch {
	case errors.Is(err, sshlink.ErrUnsupported) && !*resume:
		return plain("-t") // a command gets a terminal from ghossh, but not from ssh
	case errors.Is(err, sshlink.ErrAuth):
		// Start over: reading the terminal can't be stopped in this process,
		// and ssh is about to ask for a password.
		if self, e := os.Executable(); e == nil {
			again := append([]string{"ghossh", "--resume"}, host.Options...)
			return 255, syscall.Exec(self, append(again, host.Host, id), os.Environ())
		}
	case errors.Is(err, sshlink.ErrSSH):
		return 255, nil
	}
	return code, err
}

// quiet drops errors that ssh has already explained.
func quiet(err error) error {
	if errors.Is(err, sshlink.ErrSSH) {
		return nil
	}
	return err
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
	ready := cfg.Ready
	closed := make(chan os.Signal, 1)
	cfg.Closed = closed
	cfg.Ready = func(session string) {
		old, _ = term.MakeRaw(fd)
		signal.Notify(closed, syscall.SIGHUP, syscall.SIGTERM)
		if ready != nil {
			ready(session)
		}
	}
	code, err := client.Run(cfg)
	if old != nil {
		_ = term.Restore(fd, old)
	}
	if old != nil && err != nil {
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
