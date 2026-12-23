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

- Neovim: `sdk/nvim`   pi: `sdk/pi`   Emacs: `sdk/emacs`   JavaScript: `sdk/js`   Go: `leh`
- Programs that send no hints (shells, Claude Code, Codex) work too: ghosh's
  server watches the program from beside it and makes the hints. The first few
  keys at a new prompt then still wait for the network.

## Measured against ssh and mosh

Real `ssh`, `mosh` 1.4.0 and `ghosh`, each in a real terminal, over the same
simulated link. Each case is three runs of 35 typed characters, then 7 edits in
the middle of the line. "Hints: no" programs are unmodified.

**Time to draw**: from the key press until the character is on the user's
screen. In programs that follow the standard, ghosh draws every key at once.
mosh has to guess: it waits at the start of a line and whenever it loses track.
Without hints ghosh guesses too, and the two are closer; in
agy mosh was slightly ahead.

**Keys drawn within 16 ms, typing**

| Program | Hints | Link | ssh | mosh | mosh, always | ghosh |
|---|---|---|---:|---:|---:|---:|
| emacs | yes | 50 ms | 0% | 96% | 94% | 100% |
| emacs | yes | 150 ms | 0% | 91% | 90% | 100% |
| emacs | yes | 400 ms, 5% loss | 0% | 78% | 77% | 100% |
| js | yes | 50 ms | 0% | 64% | 52% | 100% |
| js | yes | 150 ms | 0% | 92% | 92% | 100% |
| js | yes | 400 ms, 5% loss | 0% | 79% | 80% | 100% |
| nvim | yes | 50 ms | 0% | 96% | 95% | 100% |
| nvim | yes | 150 ms | 0% | 92% | 92% | 100% |
| nvim | yes | 400 ms, 5% loss | 0% | 77% | 73% | 100% |
| pi | yes | 50 ms | 0% | 97% | 96% | 100% |
| pi | yes | 150 ms | 0% | 91% | 90% | 100% |
| pi | yes | 400 ms, 5% loss | 0% | 78% | 55% | 100% |
| agy | no | 50 ms | 0% | 96% | 97% | 94% |
| agy | no | 150 ms | 0% | 90% | 91% | 88% |
| agy | no | 400 ms, 5% loss | 0% | 80% | 80% | 80% |
| bash | no | 50 ms | 0% | 96% | 94% | 97% |
| bash | no | 150 ms | 0% | 91% | 91% | 93% |
| bash | no | 400 ms, 5% loss | 0% | 80% | 53% | 83% |
| claude | no | 50 ms | 0% | 96% | 97% | 97% |
| claude | no | 150 ms | 0% | 91% | 93% | 93% |
| claude | no | 400 ms, 5% loss | 0% | 51% | 53% | 84% |
| codex | no | 50 ms | 0% | 90% | 93% | 97% |
| codex | no | 150 ms | 0% | 91% | 92% | 93% |
| codex | no | 400 ms, 5% loss | 0% | 75% | 79% | 85% |

**Keys drawn within 16 ms, editing in the middle**

| Program | Hints | Link | ssh | mosh | mosh, always | ghosh |
|---|---|---|---:|---:|---:|---:|
| emacs | yes | 50 ms | 0% | 100% | 100% | 100% |
| emacs | yes | 150 ms | 0% | 100% | 100% | 100% |
| emacs | yes | 400 ms, 5% loss | 0% | 100% | 100% | 100% |
| js | yes | 50 ms | 0% | 5% | 19% | 100% |
| js | yes | 150 ms | 0% | 100% | 100% | 100% |
| js | yes | 400 ms, 5% loss | 0% | 100% | 100% | 100% |
| nvim | yes | 50 ms | 0% | 100% | 100% | 100% |
| nvim | yes | 150 ms | 0% | 100% | 100% | 100% |
| nvim | yes | 400 ms, 5% loss | 0% | 100% | 100% | 100% |
| pi | yes | 50 ms | 0% | 100% | 100% | 100% |
| pi | yes | 150 ms | 0% | 100% | 100% | 100% |
| pi | yes | 400 ms, 5% loss | 0% | 100% | 67% | 100% |
| agy | no | 50 ms | 0% | 100% | 100% | 100% |
| agy | no | 150 ms | 0% | 100% | 100% | 100% |
| agy | no | 400 ms, 5% loss | 0% | 100% | 100% | 100% |
| bash | no | 50 ms | 0% | 100% | 100% | 100% |
| bash | no | 150 ms | 0% | 100% | 100% | 100% |
| bash | no | 400 ms, 5% loss | 0% | 100% | 67% | 100% |
| claude | no | 50 ms | 0% | 100% | 100% | 100% |
| claude | no | 150 ms | 0% | 100% | 100% | 100% |
| claude | no | 400 ms, 5% loss | 0% | 67% | 67% | 100% |
| codex | no | 50 ms | 0% | 100% | 100% | 100% |
| codex | no | 150 ms | 0% | 0% | 0% | 100% |
| codex | no | 400 ms, 5% loss | 0% | 100% | 100% | 100% |

mosh does well at edits in most programs. The exceptions here were Codex at
150 ms and the JavaScript example at 50 ms.

**Time to confirm**: until the program's own output is back, measured with
prediction off. Nothing can beat the round trip. ghosh runs over ssh and takes
as long; mosh paces its updates and takes a little longer.

**Time to confirm, typing (p50 / p95 ms)**

| Program | Hints | Link | ssh | mosh | ghosh |
|---|---|---|---:|---:|---:|
| emacs | yes | 50 ms | 52 / 52 | 61 / 80 | 52 / 53 |
| emacs | yes | 150 ms | 152 / 153 | 200 / 240 | 153 / 154 |
| emacs | yes | 400 ms, 5% loss | 461 / 844 | 647 / 779 | 467 / 844 |
| js | yes | 50 ms | 51 / 52 | 61 / 75 | 51 / 52 |
| js | yes | 150 ms | 152 / 153 | 201 / 238 | 152 / 153 |
| js | yes | 400 ms, 5% loss | 469 / 1001 | 646 / 883 | 473 / 848 |
| nvim | yes | 50 ms | 51 / 52 | 61 / 80 | 52 / 52 |
| nvim | yes | 150 ms | 152 / 153 | 196 / 234 | 152 / 153 |
| nvim | yes | 400 ms, 5% loss | 478 / 848 | 651 / 846 | 467 / 858 |
| pi | yes | 50 ms | 52 / 52 | 61 / 79 | 52 / 53 |
| pi | yes | 150 ms | 152 / 153 | 193 / 245 | 153 / 154 |
| pi | yes | 400 ms, 5% loss | 474 / 1061 | 650 / 799 | 477 / 873 |
| agy | no | 50 ms | 62 / 68 | 71 / 88 | 62 / 69 |
| agy | no | 150 ms | 160 / 168 | 200 / 245 | 163 / 168 |
| agy | no | 400 ms, 5% loss | 474 / 848 | 662 / 853 | 510 / 997 |
| bash | no | 50 ms | 51 / 51 | 61 / 78 | 51 / 52 |
| bash | no | 150 ms | 152 / 152 | 191 / 233 | 152 / 153 |
| bash | no | 400 ms, 5% loss | 488 / 857 | 652 / 874 | 468 / 860 |
| claude | no | 50 ms | 52 / 53 | 62 / 80 | 53 / 55 |
| claude | no | 150 ms | 153 / 154 | 209 / 245 | 153 / 154 |
| claude | no | 400 ms, 5% loss | 458 / 843 | 665 / 955 | 492 / 940 |
| codex | no | 50 ms | 54 / 54 | 63 / 80 | 54 / 55 |
| codex | no | 150 ms | 154 / 155 | 199 / 252 | 154 / 155 |
| codex | no | 400 ms, 5% loss | 624 / 1071 | 655 / 775 | 639 / 1107 |

Limits: the link is a relay on one machine, not a real network. For ssh and
ghosh (TCP) a lost packet is a stall; for mosh (UDP) it is really dropped. The
terminal's own drawing time is left out; it is the same for all three. Programs
ran side by side, and with three runs a few percent is noise.

`demo/compare.sh && demo/compare.py` runs it again and also prints delays in
milliseconds. `demo/bench.sh` tests ghosh alone, in one process.
`demo/ssh_test.py host` checks the ssh transport.

## Build

    mise install && mise run libghostty && mise run build

See [docs/PLAN.md](docs/PLAN.md) for the design and what is left.
