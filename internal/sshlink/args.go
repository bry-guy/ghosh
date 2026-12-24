package sshlink

import (
	"slices"
	"strings"
)

// Args is an ssh command line, taken apart just enough to add to it.
type Args struct {
	Options []string // before and after the host, as given
	Host    string
	Command []string
	// Plain says that ssh should run this by itself: it isn't a terminal
	// session (-N, -W, ...).
	Plain bool
}

const (
	withValue = "BbcDEeFIiJLlmOopPQRSWw" // ssh's options that take a value
	plainOnly = "fGMNnOQsTVW"            // and the ones ghossh has no part in
)

// Parse reads a command line as ssh does: options may also follow the host.
func Parse(args []string) Args {
	var a Args
	for len(args) > 0 {
		s := args[0]
		if s == "--" {
			args = args[1:]
			if a.Host == "" && len(args) > 0 {
				a.Host, args = args[0], args[1:]
			}
			break
		}
		if len(s) < 2 || s[0] != '-' {
			if a.Host != "" {
				break
			}
			a.Host, args = s, args[1:]
			continue
		}
		n := 1
		tty := true
		for i := 1; i < len(s); i++ {
			if strings.IndexByte(plainOnly, s[i]) >= 0 {
				a.Plain = true
			}
			if s[i] != 't' {
				tty = false
			}
			if strings.IndexByte(withValue, s[i]) >= 0 {
				if i == len(s)-1 {
					n = 2
				}
				break
			}
		}
		n = min(n, len(args))
		if !tty { // -t is what ghossh always does
			a.Options = append(a.Options, args[:n]...)
		}
		args = args[n:]
	}
	a.Command = slices.Clone(args)
	a.Plain = a.Plain || a.Host == ""
	return a
}
