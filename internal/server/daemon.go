package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/bry-guy/ghossh/internal/wire"
)

// keepExit is how long a finished session waits to tell its client.
const keepExit = 10 * time.Minute

// abandoned is how long a shell with nothing running waits for its user.
const abandoned = 7 * 24 * time.Hour

var validID = regexp.MustCompile(`^[0-9a-f]{8}$`)

// dir holds one socket per session, for this user only.
func dir() (string, error) {
	base := os.Getenv("XDG_RUNTIME_DIR")
	if st, err := os.Stat(base); base == "" || err != nil || !st.IsDir() {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	d := filepath.Join(base, "ghossh")
	if err := os.MkdirAll(d, 0o700); err != nil {
		return "", err
	}
	return d, os.Chmod(d, 0o700)
}

// remove deletes the files of a session that has ended.
func remove(path string) {
	for _, ext := range []string{".sock", ".clip", ".agent", ".log", ".info"} {
		os.Remove(path + ext)
	}
}

// List is the sessions on this machine, one line each: id, start, command.
func List() []string {
	d, err := dir()
	if err != nil {
		return nil
	}
	socks, _ := filepath.Glob(filepath.Join(d, "*.sock"))
	var ids []string
	for _, p := range socks {
		id := strings.TrimSuffix(filepath.Base(p), ".sock")
		if !validID.MatchString(id) {
			continue
		}
		c, err := net.Dial("unix", p)
		if err != nil {
			remove(filepath.Join(d, id)) // its daemon was killed
			continue
		}
		c.Close()
		info, _ := os.ReadFile(filepath.Join(d, id+".info"))
		ids = append(ids, id+"  "+string(info))
	}
	return ids
}

// Relay joins a client on rw to a session, which it starts if needed.
func Relay(rw io.ReadWriter) error {
	if _, err := io.WriteString(rw, wire.Magic); err != nil {
		return err
	}
	t, b, err := wire.Read(rw)
	if err != nil {
		return err
	}
	var h wire.HelloMsg
	if t != wire.Hello || json.Unmarshal(b, &h) != nil {
		return errors.New("bad hello")
	}
	conn, err := join(h.Session)
	if err != nil {
		return wire.WriteJSON(rw, wire.Welcome, wire.WelcomeMsg{Err: err.Error()})
	}
	defer conn.Close()
	if err := wire.Write(conn, wire.Hello, b); err != nil {
		return err
	}
	go func() {
		_, _ = io.Copy(conn, rw)
		conn.Close()
	}()
	_, _ = io.Copy(rw, conn)
	return nil
}

func join(id string) (net.Conn, error) {
	d, err := dir()
	if err != nil {
		return nil, err
	}
	fresh := id == ""
	if fresh {
		var b [4]byte
		_, _ = rand.Read(b[:])
		id = hex.EncodeToString(b[:])
	} else if !validID.MatchString(id) {
		return nil, errors.New("no such session")
	}
	path := filepath.Join(d, id)

	// The session's programs use this name, so that agent forwarding
	// follows the newest connection.
	if agent := os.Getenv("SSH_AUTH_SOCK"); agent != "" {
		tmp := path + ".agent.new"
		os.Remove(tmp)
		if os.Symlink(agent, tmp) == nil {
			_ = os.Rename(tmp, path+".agent")
		}
	}
	if !fresh {
		c, err := net.Dial("unix", path+".sock")
		if err != nil {
			remove(path)
			return nil, errors.New("no such session")
		}
		return c, nil
	}

	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	log, err := os.OpenFile(path+".log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(self, "_session", id)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if _, err := os.Lstat(path + ".agent"); err == nil {
		cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+path+".agent")
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	_ = cmd.Process.Release()
	for range 200 {
		if c, err := net.Dial("unix", path+".sock"); err == nil {
			return c, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return nil, errors.New("the session did not start; see " + path + ".log")
}

// Daemon holds one session until its program ends.
func Daemon(id string) error {
	if !validID.MatchString(id) {
		return errors.New("bad session id")
	}
	d, err := dir()
	if err != nil {
		return err
	}
	path := filepath.Join(d, id)
	l, err := net.Listen("unix", path+".sock")
	if err != nil {
		return err
	}
	clip, err := net.Listen("unix", path+".clip")
	if err != nil {
		return err
	}
	defer func() {
		l.Close()
		clip.Close()
		remove(path)
	}()

	var s *Session
	told := make(chan struct{}, 1)
	accept := make(chan net.Conn)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			accept <- c
		}
	}()
	ended := make(chan struct{})
	var expire <-chan time.Time
	var hungUp <-chan struct{}
	idle := time.NewTicker(time.Hour)
	defer idle.Stop()
	start := time.After(30 * time.Second) // a client that never says hello
	for {
		select {
		case c := <-accept:
			_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
			t, b, err := wire.Read(c)
			var h wire.HelloMsg
			if err != nil || t != wire.Hello || json.Unmarshal(b, &h) != nil {
				c.Close() // List, for one
				continue
			}
			_ = c.SetReadDeadline(time.Time{})
			if s == nil {
				start = nil
				env := append(h.Env, "ORANGEADE_SOCKET="+path+".clip", "GHOSSH_SESSION="+id)
				if s, err = Start(id, command(h.Cmd), env, h.Cols, h.Rows); err != nil {
					_ = wire.WriteJSON(c, wire.Welcome, wire.WelcomeMsg{Err: err.Error()})
					c.Close()
					return err
				}
				hungUp = s.hungUp
				what := strings.Join(h.Cmd, " ")
				if what == "" {
					what = "shell"
				}
				_ = os.WriteFile(path+".info", []byte(time.Now().Format("2006-01-02 15:04")+"  "+what), 0o600)
				go s.Forward(clip)
				go func() { s.Wait(); close(ended) }()
			}
			go func() {
				if s.Serve(c, h) == nil {
					told <- struct{}{}
				}
			}()
		case <-ended:
			ended, expire = nil, time.After(keepExit)
		case <-idle.C:
			if s != nil && s.Abandoned(abandoned) {
				s.Hangup()
			}
		case <-hungUp:
			// As sshd does. The pty closes with this process, and the
			// system then tells the programs in it.
			return nil
		case <-told:
			return nil
		case <-expire:
			return nil
		case <-start:
			return errors.New("no client")
		}
	}
}

// command does what sshd does: a login shell, or the words given to a shell.
func command(words []string) []string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	if len(words) == 0 {
		return []string{shell, "-l"}
	}
	return []string{shell, "-c", strings.Join(words, " ")}
}
