# ghosh

ssh, but typing feels local and sessions survive the network.

    ghosh host              a shell there
    ghosh host claude       a program there
    ghosh -r host           back to the session you left
    ghosh -local -lag 200ms -- nvim    try it without a host

It uses your own `ssh`, so keys, `~/.ssh/config` and jump hosts work, and it
copies itself to the host the first time. Your terminal gets the program's own
output, so scrollback, images and links behave as they do locally. The remote
clipboard and `xdg-open` work through
[orangeade](https://github.com/bry-guy/orangeade) (install it on the host;
ghosh sets `ORANGEADE_SOCKET`).

## Local Echo Hints

Programs can say where their caret is and which keys are plain edits, in one
short escape sequence per frame: [the draft standard](spec/local-echo-hints.md),
OSC 7600. The terminal then shows typing at once and never has to guess.

- Neovim: `sdk/nvim`   pi: `sdk/pi`   Go: `leh`   JavaScript, Emacs: in progress
- Programs that send no hints (shells, Claude Code, Codex) work too: ghosh's
  server watches the program from beside it and makes the hints. The first few
  keys at a new prompt then still wait for the network.

## Measured

Typing 35 characters, key press to bytes at the user's terminal. The link is
simulated in-process (TCP-like, with stalls for lost packets). "Off" is what
plain ssh shows. Pi and Neovim send hints; the others are unmodified.
"Taken back" counts times shown text disappeared again.

| App | Link | Off: p50 / p95 | On: p50 / p95 | Within 16 ms | Taken back | Screen right at end |
|---|---|---:|---:|---:|---:|---|
| bash | 50 ms | 51 / 51 ms | 0 / 0 ms | 97% | 0 | yes |
| bash | 150 ms | 152 / 152 ms | 0 / 80 ms | 94% | 0 | yes |
| bash | 300 ms | 301 / 302 ms | 0 / 201 ms | 91% | 0 | yes |
| bash | 400 ms, 5% loss | 472 / 859 ms | 0 / 341 ms | 89% | 0 | yes |
| nvim | 50 ms | 59 / 60 ms | 0 / 0 ms | 100% | 0 | yes |
| nvim | 150 ms | 160 / 161 ms | 0 / 0 ms | 100% | 0 | yes |
| nvim | 300 ms | 310 / 311 ms | 0 / 0 ms | 100% | 0 | yes |
| nvim | 400 ms, 5% loss | 564 / 1104 ms | 0 / 346 ms | 89% | 0 | yes |
| pi | 50 ms | 60 / 61 ms | 0 / 0 ms | 100% | 0 | yes |
| pi | 150 ms | 161 / 162 ms | 0 / 0 ms | 100% | 0 | yes |
| pi | 300 ms | 310 / 311 ms | 0 / 0 ms | 100% | 0 | yes |
| pi | 400 ms, 5% loss | 596 / 1218 ms | 0 / 0 ms | 100% | 0 | yes |
| claude | 50 ms | 52 / 53 ms | 0 / 52 ms | 91% | 0 | yes |
| claude | 150 ms | 153 / 153 ms | 0 / 21 ms | 94% | 1 | yes |
| claude | 300 ms | 303 / 304 ms | 0 / 44 ms | 94% | 1 | yes |
| claude | 400 ms, 5% loss | 668 / 1141 ms | 0 / 654 ms | 77% | 1 | yes |
| codex | 50 ms | 53 / 54 ms | 0 / 0 ms | 97% | 1 | yes |
| codex | 150 ms | 153 / 154 ms | 0 / 46 ms | 94% | 0 | yes |
| codex | 300 ms | 304 / 304 ms | 0 / 227 ms | 91% | 0 | yes |
| codex | 400 ms, 5% loss | 780 / 860 ms | 0 / 385 ms | 86% | 0 | yes |

Not included: the terminal's own drawing time, real networks, and a comparison
with mosh. Run it again with `demo/bench.sh`; check the ssh transport with
`demo/ssh_test.py`.

## Build

    mise install && mise run libghostty && mise run build

See [docs/PLAN.md](docs/PLAN.md) for the design and what is left.
