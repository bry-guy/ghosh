package synth

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// Prompts knows where typing is echoed, so that even the first key at a
// prompt can be predicted. A place counts as known if it is a shell's prompt,
// one of the agents below, or somewhere typing was echoed before.
type Prompts struct {
	mu   sync.Mutex
	file string // hashes, one per line; "" to keep them in memory
	seen map[string]bool
}

var (
	shells = []string{"bash", "zsh", "fish", "sh", "dash", "ksh"}
	agents = map[string]string{"claude": "❯", "codex": "›", "agy": ">"}
	// In these a key is as likely a command as text.
	modal = []string{"vi", "vim", "nvim", "view", "hx", "kak", "less", "man", "more"}
)

const maxPrompts = 1000

func IsShell(program string) bool { return slices.Contains(shells, program) }

func OpenPrompts(file string) *Prompts {
	p := &Prompts{file: file, seen: map[string]bool{}}
	b, _ := os.ReadFile(file)
	for _, h := range strings.Fields(string(b)) {
		p.seen[h] = true
	}
	return p
}

// key hides the text: a prompt can hold anything that is on screen.
func key(program, prompt string) string {
	h := sha256.Sum256([]byte(program + "\x00" + prompt))
	return hex.EncodeToString(h[:12])
}

func (p *Prompts) known(program, prompt string) bool {
	text := strings.TrimSpace(prompt)
	if text == "" || slices.Contains(modal, program) {
		return false
	}
	if IsShell(program) {
		last, _ := utf8.DecodeLastRuneInString(text)
		return strings.ContainsRune("$#%>❯➜λ»", last)
	}
	if text == agents[program] {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen[key(program, prompt)]
}

// learn records that typing after prompt was echoed.
func (p *Prompts) learn(program, prompt string) {
	if program == "" || strings.TrimSpace(prompt) == "" || p.known(program, prompt) || slices.Contains(modal, program) {
		return
	}
	k := key(program, prompt)
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.seen) >= maxPrompts {
		return
	}
	p.seen[k] = true
	if p.file == "" || os.MkdirAll(filepath.Dir(p.file), 0o700) != nil {
		return
	}
	if f, err := os.OpenFile(p.file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.WriteString(k + "\n")
		f.Close()
	}
}
