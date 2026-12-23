# ghosh: plan and handoff

ghosh is ssh, but good: `ghosh host` and you are on the remote machine, with
typing that feels local, a session that survives the network, and a clipboard
that works. No status bars, underlines or banners. The standard it is built on,
[Local Echo Hints](../spec/local-echo-hints.md) (LEH, OSC 7600), is separate and
useful to any terminal.

## Design decisions

| Decision | Why |
|---|---|
| Go, with `libghostty-vt` through `go.mitchellh.com/libghostty` | One static binary, easy cross-builds with `zig cc`, and orangeade (Go) can be imported. Ghostty's emulator on both ends. |
| The client passes output bytes through to your terminal | Scrollback, images, links and key protocols keep working because your own terminal does them. mosh redraws the screen itself, which is where its oddities come from. |
| A shadow emulator on each side | Client: to know what is on screen, to predict and to erase a prediction. Server: for reattach, and to make hints for programs that send none. |
| Prediction = last frame + unhandled keys | Spec 4.2. No epochs or timeouts in the client. |
| Guessing happens on the server only | It sits next to the program with no network delay, so it can see what each key did. It turns that into ordinary LEH hints, so the client has one code path. |
| First transport: ssh's stdin/stdout | Your keys, config, agent, jump hosts and firewalls already work. No port, no daemon to set up. QUIC comes later, behind the same interface. |
| Overlay is drawn with relative cursor moves | The shadow and the real terminal agree on where the cursor is even when absolute rows differ (ssh started mid-screen, resize reflow). |

## Layout

    spec/                 the standard
    leh/                  Go: parse and build hints (no dependencies)
    internal/predict/     pure prediction engine: (row, hint, keys) -> row
    internal/vt/          thin layer over libghostty
    internal/wire/        frames between client and server
    internal/server/      pty, session, replay buffer, hint synthesis
    internal/client/      raw tty, passthrough, overlay
    cmd/ghosh/            the tool
    cmd/leh/              `leh check -- prog`: conformance; `leh trace`: show hints
    cmd/lagbench/         latency measurement, writes demo/out/*.json
    sdk/js, sdk/nvim, sdk/emacs, sdk/pi
    demo/                 how to run the comparison, and results

## Work items

Status: `[ ]` open, `[~]` in progress, `[x]` done. Each has a check to run.

- [x] 1 Spec draft, with one outside review taken in
- [x] 2 `leh` package. `go test ./leh`
- [x] 3 `internal/predict`. `go test ./internal/predict`
- [x] 4 `internal/vt`. `go test ./internal/vt`
- [x] 5 Session, client, simulated link. `ghosh -local -lag 200ms -- nvim`
- [x] 6 `cmd/lagbench`, `demo/bench.sh`, `demo/table.py`
- [x] 7 Native hints: pi, nvim, emacs (`sdk/emacs/tty_test.py`, `leh-test.el`), js (`node --test`)
- [x] 8 `internal/synth`: hints for programs that send none. Checked with bash, claude, codex
- [x] 9 ssh transport, self-install, resume. `demo/ssh_test.py host`
- [x] 10 Clipboard socket for orangeade. Checked with an echo server, not yet with a Mac clipboard
- [ ] 11 `cmd/leh check -- prog`: run a program with no lag, type, and compare each hint with the screen
- [x] 12 agy in `demo/apps.sh` (uses the real login; nothing is submitted)
- [x] 13 ssh and mosh over the same link: `demo/compare.sh`, `demo/compare.py`
- [ ] 14 macOS and arm64 builds, so that a Mac can install on a Linux host (`ghosh-linux-amd64` beside the binary)
- [~] 15 Client tests: `overlay_test.go` started; the rest is only covered end to end. `demo/password_test.py`
- [ ] 16 Wrapping: typing stops being predicted for a round trip at the end of a row
- [ ] 17 QUIC transport: over ssh, one lost packet still delays all output behind it

## Known gaps

- Emacs with a themed background: the first character on an empty row is drawn in the terminal's default colors.
- After Neovim or Emacs indents a line, Left and Backspace into the indent wait for the network (`b=0`), so that
  Backspace over fresh typing doesn't have to.
- agy: mosh draws a few percent more keys at once than ghosh does (`demo/compare.py`). Its frames are
  slow (10 ms); look at how long `internal/synth` takes to make its first hint.
- Synthesized hints: shells with inline suggestions (fish, zsh-autosuggestions)
  get no prediction while a suggestion shows.
- pi asks for hints once per session. After an external editor its count is off;
  the server notices and falls back to matching (spec 3.2).
- A large clipboard image shares the connection with keys.
- Sessions left behind stay until their program ends. `ghosh -l host` lists them.

## Working here

    mise install && mise run libghostty && mise run build && mise run test

- `go.mitchellh.com/libghostty` and `scripts/libghostty.sh` are pinned together.
- osewa, mosh, zmosh and pi-editor-hints are prior art to read, not to copy.
  mosh and posh are GPL: do not port their code.
- Update this file's status with each commit.
