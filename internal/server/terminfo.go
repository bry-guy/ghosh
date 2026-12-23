package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func lookup(env []string, name, otherwise string) string {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, name+"="); ok {
			otherwise = v // the last one counts
		}
	}
	return otherwise
}

// hasTerminfo reports whether this host knows the terminal. New terminals'
// names are often missing, which breaks every full-screen program.
func hasTerminfo(term string) bool {
	if term == "" || strings.Contains(term, "/") {
		return false
	}
	home, _ := os.UserHomeDir()
	dirs := []string{os.Getenv("TERMINFO"), filepath.Join(home, ".terminfo"), "/etc/terminfo", "/lib/terminfo",
		"/usr/share/terminfo", "/usr/lib/terminfo", "/usr/local/share/terminfo", "/opt/homebrew/share/terminfo"}
	dirs = append(dirs, filepath.SplitList(os.Getenv("TERMINFO_DIRS"))...)
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, sub := range []string{term[:1], fmt.Sprintf("%x", term[0])} { // Linux, macOS
			if _, err := os.Stat(filepath.Join(d, sub, term)); err == nil {
				return true
			}
		}
	}
	return false
}
