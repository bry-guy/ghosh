package sshlink

import (
	"slices"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in, options, host, command string
		plain                      bool
	}{
		{"host", "", "host", "", false},
		{"-p 22 me@host ls -l", "-p 22", "me@host", "ls -l", false},
		{"-p22 -vA host", "-p22 -vA", "host", "", false},
		{"host -p 22 top -d 1", "-p 22", "host", "top -d 1", false},
		{"-t host tmux", "", "host", "tmux", false},
		{"-AL 1:b:2 host", "-AL 1:b:2", "host", "", false},
		{"-o User=n host", "-o User=n", "host", "", false},
		{"-NL 1:b:2 host", "-NL 1:b:2", "host", "", true},
		{"-W a:1 host", "-W a:1", "host", "", true},
		{"-- host ls", "", "host", "ls", false},
		{"-V", "-V", "", "", true},
		{"-p", "-p", "", "", true},
		{"", "", "", "", true},
	} {
		a := Parse(strings.Fields(c.in))
		if !slices.Equal(a.Options, strings.Fields(c.options)) || a.Host != c.host ||
			!slices.Equal(a.Command, strings.Fields(c.command)) || a.Plain != c.plain {
			t.Errorf("%q: %+v", c.in, a)
		}
	}
}
