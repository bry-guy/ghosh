# ghossh

**ghossh is ssh with typing that feels local.** Keys appear instantly on slow links,
and sessions survive dropped connections. It runs over your existing ssh and is built
on libghostty.

It implements **[Local Echo Hints (OSC 7600)](spec/local-echo-hints.md)**, a proposed
terminal protocol. Full-screen apps such as coding agents and editors describe their
text field and what typing does there, so the terminal can draw each key before the
server receives it. The app's next frame always wins.

    ghossh host                same options and config as ssh
    ghossh host claude
    ghossh --resume host       back to a session that is still running
    ghossh --local --lag 200ms nvim      see it without a host

The protocol doesn't depend on ghossh. For programs that don't send hints, ghossh's
server watches them from beside, without lag, and writes the hints itself. That is a
guess: when it is wrong, the wrong character shows for about one round trip, until the
program's own output replaces it. `Guess no` in `~/.ghossh` leaves only the hints;
`--no-predict` turns off both.

## Does it work?

Share of typed keys on screen within 16 ms (one frame), over simulated links:

| | Link | ssh | mosh | ghossh |
|---|---|---:|---:|---:|
| Send hints: Neovim, Emacs, pi, a JavaScript example | 50 ms | 0% | 58–96% | 100% |
|  | 150 ms | 0% | 91–92% | 100% |
|  | 400 ms, 5% loss | 0% | 72–80% | 100% |
| Unmodified: bash, Claude Code, Codex, agy | 50 ms | 0% | 92–96% | 100% |
|  | 150 ms | 0% | 89–91% | 100% |
|  | 400 ms, 5% loss | 0% | 78–81% | 100% |

What you see and what the program has answered are two different times. **Draw**
is until the character is on your screen; **round trip** is until the program's
own output is back, measured with prediction off. On the 150 ms link, median / 95th
percentile in ms:

| Program | Hints | ssh, both | mosh draw | mosh round trip | ghossh draw | ghossh round trip |
|---|---|---:|---:|---:|---:|---:|
| Emacs | yes | 152 / 153 | 0 / 108 | 192 / 240 | 0 / 0 | 152 / 156 |
| JavaScript example | yes | 152 / 152 | 0 / 117 | 198 / 236 | 0 / 0 | 152 / 154 |
| Neovim | yes | 152 / 153 | 0 / 108 | 205 / 241 | 0 / 0 | 152 / 154 |
| pi | yes | 152 / 154 | 0 / 116 | 198 / 240 | 0 / 0 | 153 / 153 |
| agy | no | 161 / 168 | 0 / 131 | 209 / 273 | 0 / 0 | 163 / 168 |
| bash | no | 152 / 152 | 0 / 150 | 199 / 238 | 0 / 0 | 152 / 154 |
| Claude Code | no | 153 / 155 | 0 / 142 | 202 / 244 | 0 / 0 | 153 / 155 |
| Codex | no | 154 / 156 | 0 / 119 | 203 / 242 | 0 / 1 | 154 / 156 |

Without their hints, through the same ghossh on the 150 ms link, Neovim gets 87%, pi
94% and Emacs 0%.

With ssh the two are the same. ghossh hides the round trip but can't shorten it: here
it is within 3 ms of ssh's. Over the internet (Seattle to Virginia, bash): ssh 64 / 65,
ghossh draw 0 / 0, ghossh round trip 65 / 66. Other links, method and limits: [demo](demo/README.md).

## Compared with ssh

It runs your own `ssh`, so keys, config, agents, jump hosts and port forwarding
work, and it needs no open port and no setup: it copies itself to
`~/.cache/ghossh` on the host the first time.

- Lose the network, change it, or sleep: keep typing, it reconnects.
- Your terminal gets the program's own output, so scrollback, images and links
  work. mosh replaces them with its own drawing.
- Remote clipboard and `xdg-open` reach your machine if
  [orangeade](https://github.com/bry-guy/orangeade) is on the host.
- Pipes, scripts, `-N`, `-W`, and hosts that can't run ghossh go to plain ssh.
  `scp`, `rsync` and `git` keep using ssh themselves.

Closing the window ends the session, as with ssh. To have only the program itself
end it on some hosts, or to get instant typing only from programs that send hints, use
`~/.ghossh` on your machine. It is written like `~/.ssh/config`, and the first match
counts for each setting:

    Host devbox *.agents
      OnWindowClose keep
    Host prod
      Guess no

`ghossh --resume host` brings a kept session back. A kept shell with nothing running
in it is ended after a week.

## Install

    mise use -g github:bry-guy/ghossh

or unpack a [release](https://github.com/bry-guy/ghossh/releases) into a directory on
your `PATH`. Keep its files together: `ghossh` is for your system, the others are
what it copies to hosts. To build them: `mise install && mise x -- scripts/release.sh`.

## Add hints to a program

Integrations: [Neovim](sdk/nvim), [Emacs](sdk/emacs), [pi](sdk/pi),
[JavaScript](sdk/js), [Go](leh). For anything else the spec's appendix is the
whole job. `leh` then types into your program and compares its hints with what it
draws:

    mise run build && bin/leh yourprogram

MIT licensed.
