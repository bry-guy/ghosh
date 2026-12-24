package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/creack/pty"

	"github.com/bry-guy/ghossh/internal/lag"
)

// remote is where the real tools connect to.
type remote struct {
	sshd   string // address of an sshd
	config string // ssh config with a host named "bench"
	ghossh  string // the ghossh binary
	real   bool   // it is another machine: start and stop things over ssh
}

var moshConnect = regexp.MustCompile(`MOSH CONNECT (\d+) (\S+)`)

// startVia runs script through a tool, as a user would, in a real terminal.
// stop ends the program, and with it the tool's server side.
func startVia(tool string, link lag.Link, r remote, script string, cols, rows int) (tty *os.File, stop func(), err error) {
	pidFile := fmt.Sprintf("/tmp/lagbench-%d", time.Now().UnixNano())
	script = "echo $$ > " + pidFile + "; " + script
	run := func(command string) ([]byte, error) { // where the program runs
		if r.real && tool != "local" {
			return exec.Command("ssh", "-F", r.config, "bench", command).CombinedOutput()
		}
		return exec.Command("sh", "-c", command).CombinedOutput()
	}

	var cmd *exec.Cmd
	name, mode, _ := strings.Cut(tool, "-")
	switch name {
	case "local":
		cmd = exec.Command("sh", "-c", script)
	case "ssh", "ghossh":
		port, err := link.RelayTCP(r.sshd)
		if err != nil {
			return nil, nil, err
		}
		ssh := []string{"ssh", "-F", r.config, "-p", strconv.Itoa(port)}
		if name == "ssh" {
			cmd = exec.Command(ssh[0], append(ssh[1:], "-tt", "bench", script)...)
			break
		}
		args := ssh[1:]
		if mode == "off" {
			args = append([]string{"--no-predict"}, args...)
		}
		cmd = exec.Command(r.ghossh, append(args, "bench", script)...)
	case "mosh":
		addr, _, err := net.SplitHostPort(r.sshd)
		if err != nil {
			return nil, nil, err
		}
		bind := "-i " + addr
		if r.real {
			bind = "-s"
		}
		out, err := run("LC_ALL=C.UTF-8 mosh-server new " + bind + " -- sh -c '" + strings.ReplaceAll(script, "'", `'\\''`) + "'")
		m := moshConnect.FindSubmatch(out)
		if err != nil || m == nil {
			return nil, nil, fmt.Errorf("mosh-server: %v: %s", err, out)
		}
		port, err := link.RelayUDP(net.JoinHostPort(addr, string(m[1])))
		if err != nil {
			return nil, nil, err
		}
		cmd = exec.Command("mosh-client", "127.0.0.1", strconv.Itoa(port))
		display := map[string]string{"": "adaptive", "always": "always", "off": "never"}[mode]
		cmd.Env = append(os.Environ(), "MOSH_KEY="+string(m[2]), "MOSH_PREDICTION_DISPLAY="+display)
	default:
		return nil, nil, fmt.Errorf("unknown tool %q", tool)
	}
	tty, err = pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, nil, err
	}
	return tty, func() {
		_, _ = run("p=$(cat " + pidFile + ") && rm " + pidFile + " && kill -HUP $p && sleep 0.3 && kill -KILL $p")
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3*time.Second + 2*link.RTT):
			_ = cmd.Process.Kill()
		}
	}, nil
}
