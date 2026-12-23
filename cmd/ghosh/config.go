package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/bry-guy/ghosh/internal/client"
)

// configure applies ~/.ghosh, if there is one.
func configure(cfg *client.Config) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	path := filepath.Join(home, ".ghosh")
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if err := parseConfig(string(b), cfg); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// parseConfig reads lines of a setting and its value, with # comments.
func parseConfig(text string, cfg *client.Config) error {
	for i, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		f := strings.Fields(line)
		switch {
		case len(f) == 0:
		case f[0] != "on-close":
			return fmt.Errorf("line %d: unknown setting %q", i+1, f[0])
		case len(f) != 2 || f[1] != "end" && f[1] != "keep":
			return fmt.Errorf("line %d: on-close is end or keep", i+1)
		default:
			cfg.Keep = f[1] == "keep"
		}
	}
	return nil
}
