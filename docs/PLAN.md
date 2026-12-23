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

- [~] 1 Spec draft; outside review
- [x] 2 `leh` package. Check: `go test ./leh`
- [x] 3 `internal/predict`. Check: `go test ./internal/predict`
- [x] 4 `internal/vt`. Check: `go test ./internal/vt`
- [x] 5 `internal/wire`, server and client over a local pipe with `--lag`. Check: `ghosh --local --lag 200ms -- nvim`
- [x] 6 `cmd/lagbench`. Check: numbers for ssh-like passthrough and ghosh on the same program
- [~] 7 Native hints. Done: pi (`sdk/pi`), nvim (`sdk/nvim`). In progress: emacs, JS SDK. Also `leh check`
- [~] 8 Server hint synthesis for programs without hints: shells, claude, codex, agy
- [ ] 9 ssh transport: `ghosh host`, install itself on the host, reconnect and resume
- [ ] 10 Clipboard and URL opening through orangeade
- [ ] 11 Results and write-up in demo/
- [ ] 12 Later: QUIC transport, wrapping in the spec, macOS and arm64 builds in CI

## Working here

    mise install && mise run libghostty && mise run build && mise run test

- `go.mitchellh.com/libghostty` and `scripts/libghostty.sh` are pinned together.
- osewa, mosh, zmosh and pi-editor-hints are prior art to read, not to copy.
  mosh and posh are GPL: do not port their code.
- Update this file's status with each commit.
