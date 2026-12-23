// Package sshlink reaches a ghosh server through the user's own ssh.
package sshlink

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bry-guy/ghosh/internal/wire"
)

const (
	remotePath = `PATH="$HOME/.local/bin:$PATH"; `
	notFound   = 127
)

// OtherBuild is the relay's exit code when it is not the client's build. The
// client then installs its own. Sessions that are running keep theirs.
const OtherBuild = 86

// Build names this build: the commit, or the file's hash when it has changes.
var Build = sync.OnceValue(func() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		rev, dirty := "", true
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if rev != "" && !dirty {
			return rev
		}
	}
	self, err := os.Executable()
	if err != nil {
		return "unknown"
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return "unknown"
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))[:16]
})

type Host struct {
	SSH    []string // the ssh command and its options
	Name   string
	joined atomic.Bool
}

type conn struct {
	io.Reader
	io.WriteCloser
	cmd *exec.Cmd
}

func (c *conn) Close() error {
	_ = c.WriteCloser.Close()
	_ = c.cmd.Process.Kill()
	go func() { _ = c.cmd.Wait() }()
	return nil
}

func (h *Host) command(remote string, opts ...string) *exec.Cmd {
	args := append(append([]string{}, h.SSH[1:]...), opts...)
	return exec.Command(h.SSH[0], append(args, "-T", h.Name, remote)...)
}

// Dial opens a connection. The first may ask for a password and installs
// ghosh on the host if it is missing; later ones are silent.
func (h *Host) Dial() (io.ReadWriteCloser, error) {
	c, err := h.dial()
	var exit *exec.ExitError
	if !h.joined.Load() && errors.As(err, &exit) && (exit.ExitCode() == notFound || exit.ExitCode() == OtherBuild) {
		if err := h.install(); err != nil {
			return nil, err
		}
		c, err = h.dial()
	}
	if err != nil {
		return nil, err
	}
	h.joined.Store(true)
	return c, nil
}

// List is the sessions on the host, a line for each that starts with its id.
func (h *Host) List() ([]string, error) {
	cmd := h.command(remotePath + "exec ghosh _list")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return strings.FieldsFunc(string(out), func(r rune) bool { return r == '\n' }), err
}

func (h *Host) dial() (io.ReadWriteCloser, error) {
	opts := []string{"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2"}
	quiet := h.joined.Load()
	if quiet {
		opts = append(opts, "-o", "BatchMode=yes", "-o", "ConnectTimeout=10")
	}
	cmd := h.command(remotePath+"exec ghosh _relay "+Build(), opts...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var errs bytes.Buffer
	cmd.Stderr = &errs
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReaderSize(out, 64<<10)
	if err := skipTo(r, wire.Magic); err != nil {
		err = cmd.Wait()
		if exit := new(exec.ExitError); errors.As(err, &exit) && (exit.ExitCode() == notFound || exit.ExitCode() == OtherBuild) {
			return nil, err
		}
		if msg := strings.TrimSpace(errs.String()); msg != "" {
			return nil, errors.New(msg)
		}
		return nil, fmt.Errorf("ssh %s: %w", h.Name, err)
	}
	return &conn{r, in, cmd}, nil
}

func skipTo(r *bufio.Reader, magic string) error {
	got := make([]byte, 0, len(magic))
	for range 64 << 10 {
		b, err := r.ReadByte()
		if err != nil {
			return err
		}
		if len(got) == len(magic) {
			got = append(got[:0], got[1:]...)
		}
		if got = append(got, b); string(got) == magic {
			return nil
		}
	}
	return errors.New("no reply from ghosh on the host")
}

// install copies this program to the host.
func (h *Host) install() error {
	out, err := h.command("uname -sm").Output()
	if err != nil {
		return fmt.Errorf("ssh %s: %w", h.Name, err)
	}
	f := strings.Fields(strings.ToLower(string(out)))
	if len(f) < 2 {
		return fmt.Errorf("can't tell what %s runs on", h.Name)
	}
	arch := map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[f[len(f)-1]]
	goos := f[len(f)-2]
	path, err := binaryFor(goos, arch)
	if err != nil {
		return fmt.Errorf("ghosh is not on %s, and %w", h.Name, err)
	}
	bin, err := os.Open(path)
	if err != nil {
		return err
	}
	defer bin.Close()
	cmd := h.command(`d="$HOME/.local/bin"; mkdir -p "$d" && cat > "$d/ghosh.new" && chmod 755 "$d/ghosh.new" && mv "$d/ghosh.new" "$d/ghosh"`)
	cmd.Stdin = bin
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("installing on %s: %w: %s", h.Name, err, bytes.TrimSpace(out))
	}
	return nil
}

// binaryFor is this program, or a build for another system beside it.
func binaryFor(goos, arch string) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	if goos == runtime.GOOS && arch == runtime.GOARCH {
		return self, nil
	}
	other := fmt.Sprintf("%s-%s-%s", self, goos, arch)
	if _, err := os.Stat(other); err != nil {
		return "", fmt.Errorf("there is no build for it at %s", other)
	}
	return other, nil
}
