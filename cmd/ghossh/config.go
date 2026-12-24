package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// settings are what ~/.ghossh can set.
type settings struct {
	keep    bool // OnWindowClose keep
	noGuess bool // Guess no
}

// configure reads ~/.ghossh, if there is one, for a host as the user typed it.
func configure(host string) (settings, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return settings{}, nil
	}
	file := filepath.Join(home, ".ghossh")
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return settings{}, nil
	} else if err != nil {
		return settings{}, err
	}
	s, err := parseConfig(string(b), host)
	if err != nil {
		err = fmt.Errorf("%s: %w", file, err)
	}
	return s, err
}

// parseConfig reads the format of ssh_config: settings under Host lines, of
// which the first that matches counts, for each setting. Mistakes under other hosts are errors
// too.
func parseConfig(text, host string) (s settings, err error) {
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		host = host[i+1:]
	}
	applies, keepSet, guessSet := true, false, false
	for i, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(strings.Replace(line, "=", " ", 1))
		if len(f) == 0 {
			continue
		}
		fail := func(format string, a ...any) (settings, error) {
			return settings{}, fmt.Errorf("line %d: "+format, append([]any{i + 1}, a...)...)
		}
		switch strings.ToLower(f[0]) {
		case "host":
			if len(f) == 1 {
				return fail("Host needs a name or pattern")
			}
			if applies, err = matches(f[1:], host); err != nil {
				return fail("%v", err)
			}
		case "onwindowclose":
			if len(f) != 2 || f[1] != "end" && f[1] != "keep" {
				return fail("OnWindowClose is end or keep")
			}
			if applies && !keepSet {
				s.keep, keepSet = f[1] == "keep", true
			}
		case "guess":
			if len(f) != 2 || f[1] != "yes" && f[1] != "no" {
				return fail("Guess is yes or no")
			}
			if applies && !guessSet {
				s.noGuess, guessSet = f[1] == "no", true
			}
		default:
			return fail("unknown setting %q", f[0])
		}
	}
	return s, nil
}

// matches is ssh's rule: some pattern matches, and none with a ! does.
func matches(patterns []string, host string) (bool, error) {
	yes, no := false, false
	for _, p := range patterns {
		p, not := strings.CutPrefix(p, "!")
		ok, err := path.Match(strings.ToLower(p), strings.ToLower(host))
		if err != nil {
			return false, fmt.Errorf("bad pattern %q", p)
		}
		if ok && not {
			no = true
		} else if ok {
			yes = true
		}
	}
	return yes && !no, nil
}
