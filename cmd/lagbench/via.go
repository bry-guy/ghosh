package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"

	"github.com/bry-guy/ghosh/internal/lag"
)

// remote is where the real tools connect to.
type remote struct {
	sshd   string // address of an sshd
	config string // ssh config with a host named "bench"
	ghosh  string // the ghosh binary
}

var moshConnect = regexp.MustCompile(`MOSH CONNECT (\d+) (\S+)`)

// startVia runs script through a tool, as a user would, in a real terminal.
// stop ends the program, and with it the tool's server side.
func startVia(tool string, link lag.Link, r remote, script string, cols, rows int) (tty *os.File, stop func(), err error) {
	pidFile, err := os.CreateTemp("", "lagbench")
	if err != nil {
		return nil, nil, err
	}
	pidFile.Close()
	script = "echo $$ > " + pidFile.Name() + "; " + script

	var cmd *exec.Cmd
	name, mode, _ := strings.Cut(tool, "-")
	switch name {
	case "local":
		cmd = exec.Command("sh", "-c", script)
	case "ssh", "ghosh":
		port, err := link.RelayTCP(r.sshd)
		if err != nil {
			return nil, nil, err
		}
		ssh := []string{"ssh", "-F", r.config, "-p", strconv.Itoa(port)}
		if name == "ssh" {
			cmd = exec.Command(ssh[0], append(ssh[1:], "-tt", "bench", script)...)
			break
		}
		args := []string{"-ssh", strings.Join(ssh, " ")}
		if mode == "off" {
			args = append(args, "-no-predict")
		}
		cmd = exec.Command(r.ghosh, append(args, "bench", script)...)
	case "mosh":
		server := exec.Command("mosh-server", "new", "-i", "127.0.0.1", "--", "sh", "-c", script)
		out, err := server.CombinedOutput()
		m := moshConnect.FindSubmatch(out)
		if err != nil || m == nil {
			return nil, nil, fmt.Errorf("mosh-server: %v: %s", err, out)
		}
		port, err := link.RelayUDP("127.0.0.1:" + string(m[1]))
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
		b, _ := os.ReadFile(pidFile.Name())
		os.Remove(pidFile.Name())
		if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil && pid > 1 {
			_ = syscall.Kill(pid, syscall.SIGHUP)
			time.Sleep(300 * time.Millisecond)
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(3*time.Second + 2*link.RTT):
			_ = cmd.Process.Kill()
		}
	}, nil
}
