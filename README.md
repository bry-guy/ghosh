# ghosh

ssh, but typing shows at once and sessions survive the network.

    ghosh host                same options and config as ssh
    ghosh host claude
    ghosh --resume host       back to a session you left
    ghosh --local --lag 200ms nvim      see it without a host

**Why.** Over ssh every key waits for a round trip. mosh hides that by guessing
what the program will draw. The program doesn't have to be guessed at: it knows
where its text field is and what a key does there. So this repository has two
things:

- **[Local Echo Hints](spec/local-echo-hints.md)**, a small terminal standard:
  one escape sequence per frame with which a program tells the terminal what
  typing will do. It doesn't depend on ghosh.
- **ghosh**, which uses it. For programs that don't send hints, ghosh's server
  watches them from beside, without lag, and writes the hints itself.

## Does it work?

Share of typed keys on screen within 16 ms (one frame), over simulated links:

| | Link | ssh | mosh | ghosh |
|---|---|---:|---:|---:|
| Send hints: Neovim, Emacs, pi, a JavaScript example | 50 ms | 0% | 58–96% | 100% |
|  | 150 ms | 0% | 91–92% | 100% |
|  | 400 ms, 5% loss | 0% | 72–80% | 100% |
| Unmodified: bash, Claude Code, Codex, agy | 50 ms | 0% | 92–96% | 100% |
|  | 150 ms | 0% | 89–91% | 100% |
|  | 400 ms, 5% loss | 0% | 78–81% | 100% |

The program's real answer still takes the full round trip, as with ssh. Method,
delays and limits: [demo](demo/README.md).

## Compared with ssh

It runs your own `ssh`, so keys, config, agents, jump hosts and port forwarding
work, and it needs no open port and no setup: it copies itself to
`~/.cache/ghosh` on the host the first time.

- Lose the network, change it, or sleep: keep typing, it reconnects.
- Your terminal gets the program's own output, so scrollback, images and links
  work. mosh replaces them with its own drawing.
- Remote clipboard and `xdg-open` reach your machine if
  [orangeade](https://github.com/bry-guy/orangeade) is on the host.
- Pipes, scripts, `-N`, `-W`, and hosts that can't run ghosh go to plain ssh.
  `scp`, `rsync` and `git` keep using ssh themselves.

Closing the window leaves the session running, unlike ssh. A shell with nothing
running in it is ended after a week.

## Install

Put the files from `dist/` in one directory on your `PATH`, with the one for your
system named `ghosh`. The others are what it copies to hosts.

    mise install && mise x -- scripts/release.sh

## Add hints to a program

Integrations: [Neovim](sdk/nvim), [Emacs](sdk/emacs), [pi](sdk/pi),
[JavaScript](sdk/js), [Go](leh). For anything else the spec's appendix is the
whole job. `leh` then types into your program and compares its hints with what it
draws:

    mise run build && bin/leh yourprogram

MIT licensed.
