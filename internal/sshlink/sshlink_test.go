package sshlink

import (
	"runtime"
	"testing"
)

func TestSibling(t *testing.T) {
	const want = "/a/ghossh-plan9-mips"
	for _, self := range []string{"/a/ghossh", "/a/ghossh-" + runtime.GOOS + "-" + runtime.GOARCH} {
		if got := sibling(self, "plan9", "mips"); got != want {
			t.Errorf("%s: %s", self, got)
		}
	}
}
