# Design and what is left

## Decisions

| Decision | Why |
|---|---|
| Prediction = last frame + unhandled keys | Spec 4.2. Nothing to time out or get out of step. |
| Guessing happens on the server only | It sits next to the program, with no delay, so it can see what each key did. It makes ordinary hints, so the client has one code path. |
| Output bytes go to your terminal untouched | Scrollback, images, links and key protocols keep working. |
| A shadow libghostty screen on each side | Client: to erase a prediction. Server: for reattach, and to make hints. |
| Closing the window ends the session; losing the network doesn't | As ssh. If the host can't be reached within 10 s of closing, the session stays. |
| One window per session; the newest wins | A window that reconnects can't take it back. |
| Transport is ssh's stdin and stdout | Your keys, config and firewalls already work. |
| Go with `go.mitchellh.com/libghostty` | One static binary, cross-built with `zig cc`; orangeade is Go too. |

## Layout

    spec/               the standard, on its own
    leh/                Go: parse and build hints, no dependencies
    sdk/                Neovim, Emacs, pi, JavaScript
    internal/predict/   row + hint + keys -> row; no I/O
    internal/synth/     hints for programs that send none
    internal/vt/        layer over libghostty
    internal/wire/      frames between client and server
    internal/server/    pty, session, replay
    internal/client/    terminal, overlay, and the check behind `leh`
    internal/sshlink/   ssh's command line, and installing on the host
    cmd/                ghossh, leh, lagbench
    demo/               measurements and end-to-end tests

## Left to do

1. mosh over a real network, and a real link that loses packets.
2. macOS: the tests pass there; nobody has used it for a day yet.
3. QUIC beside ssh: one lost packet still delays all output behind it.
4. Wrapping: typing isn't predicted for a round trip at the end of a row.
5. Shell suggestions (fish, zsh-autosuggestions): no prediction while one shows.
6. Emacs: on a themed background the first character of an empty row has the
   terminal's default colors.
7. Inside tmux: tmux drops hints, so ghossh guesses, and the first keys at a new
   kind of prompt wait for a round trip.
8. A large clipboard image shares the connection with keys.
