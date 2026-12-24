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
