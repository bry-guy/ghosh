#!/bin/sh
# Starts a demo program, isolated from the user's own configuration.
# Sourced by bench.sh for setup(), run directly to start a program.
setup() { # keys to press before typing
  case $1 in
    nvim|nvim-plain) printf i ;;
    agy) printf '\r' ;; # trust the scratch folder; does nothing on an empty prompt
    claude) printf '\033[A\r' ;; # "use this API key": yes
  esac
}
case $0 in *apps.sh) ;; *) return 0 ;; esac
root=$(cd "$(dirname "$0")/.." && pwd)
home=$root/.cache/home
bin=$root/.cache/apps/node_modules/.bin
case $1 in
  bash) exec bash --norc ;;
  agy) exec agy ;; # uses your own login; nothing is submitted
  nvim) XDG_CONFIG_HOME=$home XDG_DATA_HOME=$home XDG_STATE_HOME=$home exec nvim --clean -n --cmd "set rtp+=$root/sdk/nvim" ;;
  emacs) HOME=$home exec "$root/.cache/emacs/bin/emacs" -nw -Q --eval '(setq native-comp-jit-compilation nil)' -l "$root/sdk/emacs/leh.el" -f leh-mode "$home/scratch.txt" ;;
  # Harder settings, for lehfuzz. Each run has its own files.
  nvim-config)
    d=$(mktemp -d)
    printf 'int main(void) {\n\tint total = 0;\n\tfor (;;) {\n\t\ttotal += 1; /* 日本 */\n\t}\n}\n' > "$d/a.c"
    XDG_CONFIG_HOME=$d XDG_DATA_HOME=$d XDG_STATE_HOME=$d exec nvim --clean -n --cmd "set rtp+=$root/sdk/nvim" \
      --cmd 'set number relativenumber cursorline list expandtab shiftwidth=4 smartindent' \
      -c 'syntax on' -c 'inoremap ( ()<Left>' -c 'inoremap jk <Esc>' "$d/a.c" ;;
  nvim-wrap)
    d=$(mktemp -d)
    XDG_CONFIG_HOME=$d XDG_DATA_HOME=$d XDG_STATE_HOME=$d exec nvim --clean -n --cmd "set rtp+=$root/sdk/nvim" --cmd 'set linebreak' ;;
  emacs-fresh | emacs-wrap)
    HOME=$(mktemp -d); export HOME
    [ "$1" = emacs-wrap ] && wrap='(global-visual-line-mode 1)'
    # Without this, Emacs drops what is typed ahead when a command fails.
    exec "$root/.cache/emacs/bin/emacs" -nw -Q --eval "(progn (setq command-error-function 'ignore native-comp-jit-compilation nil warning-minimum-level :emergency) $wrap)" \
      -l "$root/sdk/emacs/leh.el" -f leh-mode "$HOME/scratch.txt" ;;
  # The same three without their hints.
  nvim-plain) XDG_CONFIG_HOME=$home XDG_DATA_HOME=$home XDG_STATE_HOME=$home exec nvim --clean -n ;;
  emacs-plain) HOME=$home exec "$root/.cache/emacs/bin/emacs" -nw -Q --eval '(setq native-comp-jit-compilation nil)' "$home/scratch.txt" ;;
  pi-plain) exec pi --no-session --no-extensions ;;
  js) exec node "$root/sdk/js/example.js" ;;
  pi) exec pi --no-session --no-extensions -e "$root/sdk/pi/leh.ts" ;;
  claude)
    mkdir -p "$home"
    printf '{"hasCompletedOnboarding":true,"theme":"dark","projects":{"%s":{"hasTrustDialogAccepted":true,"hasCompletedProjectOnboarding":true}}}' "$PWD" > "$home/.claude.json"
    HOME=$home ANTHROPIC_API_KEY=sk-ant-REDACTED CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 exec "$bin/claude" ;;
  codex)
    mkdir -p "$home/.codex"
    printf '[projects."%s"]\ntrust_level = "trusted"\n' "$PWD" > "$home/.codex/config.toml"
    printf '{"OPENAI_API_KEY":"sk-fake"}' > "$home/.codex/auth.json"
    HOME=$home CODEX_HOME=$home/.codex exec "$bin/codex" --no-daemon ;;
esac
