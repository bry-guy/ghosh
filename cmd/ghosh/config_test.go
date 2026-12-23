package main

import (
	"testing"

	"github.com/bry-guy/ghosh/internal/client"
)

func TestConfig(t *testing.T) {
	for _, c := range []struct {
		text     string
		keep, ok bool
	}{
		{"", false, true},
		{"# only a comment\n\n", false, true},
		{"on-close end\n", false, true},
		{"on-close keep # tmux? no\r\n", true, true},
		{"on-close", false, false},
		{"on-close maybe", false, false},
		{"on-clsoe keep", false, false},
	} {
		var cfg client.Config
		err := parseConfig(c.text, &cfg)
		if (err == nil) != c.ok || c.ok && cfg.Keep != c.keep {
			t.Errorf("%q: keep %v, error %v", c.text, cfg.Keep, err)
		}
	}
}
