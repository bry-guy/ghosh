// Package sshlink reaches a ghossh server through the user's own ssh.
package sshlink

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/bry-guy/ghossh/internal/wire"
)

var (
	// ErrUnsupported means that the host can be reached but not run ghossh.
	ErrUnsupported = errors.New("the host can't run ghossh")
	// ErrAuth means that a new connection needs the user, for a password or
	// a changed host key.
	ErrAuth = errors.New("ssh needs you to log in again")
	// ErrSSH means that ssh failed, and has said why.
	ErrSSH = errors.New("ssh failed")
)

const needMagic = "\x00ghossh?\n"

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
		if len(rev) > 12 && !dirty {
			return rev[:12]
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
	return fmt.Sprintf("%x", sha256.Sum256(b))[:12]
})

// script runs this build on the host. If it isn't there, it asks for it on
// the same connection, so that the user logs in once. Builds are kept side by
// side; old ones go after a month.
func script(verb string) string {
	lines := []string{
		`d=$HOME/.cache/ghossh; b=$d/` + Build() + `-$(uname -m)`, // homes can be shared
		`if [ ! -x $b ]; then printf "\000ghossh?\n%s\n" "$(uname -sm)"`,
		`read n && [ "$n" -gt 0 ] || exit 0`,
		`mkdir -p $d && head -c $n | gzip -dc > $b.$$ && chmod 755 $b.$$ && mv $b.$$ $b || exit 0`,
		`find $d -type f -mtime +30 ! -name "` + Build() + `*" -exec rm -f {} +`,
		`fi; exec $b ` + verb,
	}
	return "sh -c '" + strings.Join(lines, "; ") + "'" // one line, for csh
}

type Host struct {
	Args
	SSH    string // path of ssh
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

// Dial opens a connection. The first may ask the user things, such as a
// password. Later ones never do.
func (h *Host) Dial() (io.ReadWriteCloser, error) {
	var opts []string
	if h.joined.Load() {
		// A shared connection may be the one that just died.
		opts = []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "-o", "ControlPath=none"}
	}
	c, err := h.start("_relay", opts...)
	if err != nil {
		return nil, err
	}
	h.joined.Store(true)
	return c, nil
}

// List is the sessions on the host, a line for each that starts with its id.
func (h *Host) List() ([]string, error) {
	c, err := h.start("_list", "-o", "ClearAllForwardings=yes")
	if err != nil {
		return nil, err
	}
	defer c.Close()
	b, err := io.ReadAll(c)
	return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' }), err
}

// stderr shows what ssh says until the session starts, and keeps it after.
type stderr struct {
	mu    sync.Mutex
	quiet bool
	b     bytes.Buffer
}

func (e *stderr) Write(p []byte) (int, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.quiet {
		return os.Stderr.Write(p)
	}
	if e.b.Len() < 4096 {
		e.b.Write(p)
	}
	return len(p), nil
}

func (e *stderr) hush() {
	e.mu.Lock()
	e.quiet = true
	e.mu.Unlock()
}

func (h *Host) start(verb string, opts ...string) (io.ReadWriteCloser, error) {
	// Ours come first: ssh uses the first value it gets.
	args := append(opts, "-T", "-o", "RemoteCommand=none", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2")
	args = append(append(args, h.Options...), "--", h.Host, script(verb))
	// ssh must outlive the window long enough to end the session, and the
	// system tells both of us when it closes.
	cmd := exec.Command("/bin/sh", append([]string{"-c", `trap "" HUP; exec "$@"`, "sh", h.SSH}, args...)...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	again := h.joined.Load()
	errs := &stderr{quiet: again}
	cmd.Stderr = errs
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReaderSize(out, 64<<10)
	got, err := skipTo(r, wire.Magic, needMagic)
	if got == needMagic {
		if err = h.install(r, in); err == nil {
			_, err = skipTo(r, wire.Magic)
		}
	}
	if err == nil {
		errs.hush()
		return &conn{r, in, cmd}, nil
	}
	_ = in.Close()
	code := -1
	if e := new(exec.ExitError); errors.As(cmd.Wait(), &e) {
		code = e.ExitCode()
	}
	if code == 255 {
		msg := errs.b.String()
		if again && (strings.Contains(msg, "Permission denied") || strings.Contains(msg, "verification failed")) {
			return nil, ErrAuth
		}
		return nil, ErrSSH
	}
	if again {
		return nil, ErrSSH
	}
	return nil, ErrUnsupported
}

// skipTo reads past one of the markers and returns which.
func skipTo(r *bufio.Reader, markers ...string) (string, error) {
	var got []byte
	for range 64 << 10 {
		b, err := r.ReadByte()
		if err != nil {
			return "", err
		}
		if b == 0 {
			got = got[:0]
		}
		if len(got) < 32 {
			got = append(got, b)
		}
		for _, m := range markers {
			if string(got) == m {
				return m, nil
			}
		}
	}
	return "", errors.New("no reply from ghossh on the host")
}

// install answers the script with a build for its system.
func (h *Host) install(r *bufio.Reader, w io.Writer) error {
	line, err := r.ReadString('\n')
	if err != nil {
		return err
	}
	f := strings.Fields(strings.ToLower(line))
	arch := map[string]string{"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
	if len(f) != 2 || arch[f[1]] == "" {
		_, _ = io.WriteString(w, "0\n")
		return ErrUnsupported
	}
	bin, err := os.ReadFile(binaryFor(f[0], arch[f[1]]))
	if err != nil {
		fmt.Fprintf(os.Stderr, "ghossh: no build for the host's system, so this is plain ssh: %v\n", err)
		_, _ = io.WriteString(w, "0\n")
		return ErrUnsupported
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = z.Write(bin)
	_ = z.Close()
	if _, err := fmt.Fprintf(w, "%d\n", b.Len()); err != nil {
		return err
	}
	_, err = w.Write(b.Bytes())
	return err
}

// binaryFor is this program, or the build for another system beside it.
func binaryFor(goos, arch string) string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	if goos == runtime.GOOS && arch == runtime.GOARCH {
		return self
	}
	if p, err := filepath.EvalSymlinks(self); err == nil {
		self = p
	}
	return sibling(self, goos, arch)
}

// sibling is where the build for another system is. This one may still have
// the name it was released under.
func sibling(self, goos, arch string) string {
	self = strings.TrimSuffix(self, "-"+runtime.GOOS+"-"+runtime.GOARCH)
	return self + "-" + goos + "-" + arch
}
