# Local Echo Hints

`OSC 7600`, draft, revision 0.3

Over a slow link, each key waits a round trip before it shows. The terminal
could draw it at once, but it doesn't know:

1. **Where** typing goes. Is the cursor in a text field, or parked?
2. **What** a key does there. Insert, open a menu, move in a list?
3. **When** a key has been handled. Does this frame include my last key?

The program knows all three. With this protocol it says so, in one short
sequence per frame, and the terminal shows

    last real frame + keys not handled yet

as networked games do. The program stays the authority: a wrong prediction
lasts until its next frame. Terminals can also predict by guessing the answers
from the output, but then they have to wait for evidence, and can be wrong.

A program needs a few lines to take part. Terminals without support ignore it.
Predicting menus, scrolling or program logic is not a goal.

MUST, SHOULD and MAY are used as in RFC 2119.

## 2. Overview

    program                               terminal
       | -- OSC 7600 ; ? ST ----------------> |   ask
       | <- OSC 7600 ; v=1 ST --------------- |   yes; both start counting input at 0
       |                                      |
       | -- frame, caret placed ------------> |
       | -- OSC 7600 ; n=0:b=0:a=0:w=60 ST -> |   hint
       | <- "h" "i" ------------------------- |   terminal draws "hi" at once
       | -- frame showing "h" --------------> |
       | -- OSC 7600 ; n=1:b=1:a=0:w=59 ST -> |   "h" handled: replay only "i"

## 3. Wire format

    ESC ] 7600 ; body (ESC \ | BEL)

`body` is `?`, `-`, or `key=value` pairs joined by `:`. Keys are one or more
lowercase letters. Values contain only `A-Z a-z 0-9 + / = . _ -`. Numbers are
unsigned decimal, at most 18 digits. Receivers MUST ignore unknown keys and
MUST ignore the whole sequence if a known key has an invalid value or if the
body is longer than 1024 bytes. Senders SHOULD end with `ST`.

### 3.1 Ask: `OSC 7600 ; ? ST` (program to terminal)

A supporting terminal replies on the program's input with

    OSC 7600 ; v=1 ST

`v` is the protocol version. The program MUST NOT send hints before it has the
reply. A program that needs a definite "no" can send DA1 (`CSI c`) after the
question: if the DA1 reply comes first, there is no support.

**The reply is also the input mark.** Both sides set their input count to 0 at
the reply's last byte. Everything after it that the terminal writes to the
program's input is counted in bytes: keys, pastes, mouse and focus reports, and
replies to other queries. Both sides see the same bytes in the same order, so
the counts agree with no clock or key naming. If several replies arrive, the
last one is the mark.

This holds only while the tty passes input through untouched. A program that
counts MUST have line input (`ICANON`) and flow control (`IXON`) off.

A program MUST ask again whenever its count may be off: after another program
has read from the same terminal (an external editor, a shell-out, resume from
`SIGTSTP`), after it has changed those tty modes, or after it has flushed
pending input. It MUST NOT send hints between asking and the reply. The new
reply restarts the count. A program MAY ask again at any quiet moment, to
recover from input that was lost without its knowledge.

### 3.2 Hint: `OSC 7600 ; key=value... ST` (program to terminal)

| Key | Meaning | Default |
|---|---|---|
| `n` | Input bytes handled: the count (3.1) of input bytes whose effect this frame shows. | absent, see 4.4 |
| `b` | Text cells before the caret, on the caret's row, that the ops may move over or erase. | `0` |
| `a` | Text cells from the caret to the end of the text on this row. | `0` |
| `w` | Cells from the caret to the end of the field on this row, counting the caret's cell. The terminal never draws past them. | required |
| `o` | Allowed ops, see 3.3. | `ibm` |
| `x` | base64 of UTF-8 characters that are *not* plain inserts here. | none |
| `c` | How the caret is drawn: `t` the terminal's own cursor, `r` a reverse-video cell drawn by the program. | `t` |

**The caret is where the terminal's cursor is** when the sequence is parsed,
whether or not the cursor is visible. The program moves the cursor to the caret
(most already do, for input methods) and then sends the hint. No coordinates
are sent, so nothing depends on screen origin, scrolling or panes. The program
MUST leave the cursor there at the end of every frame, visible or not: nothing
is predicted while it is elsewhere (4.5).

**Inserted text looks like the character before it** (the last of the `b`
cells). If `b` is 0 it has the SGR state at the time the sequence is parsed, so
the program sets that to what typed text will look like.

If `b` or `a` would cut a double-width character in half, the terminal ignores
the hint.

**A hint describes the whole frame it is in**, and takes effect when that frame
is complete. Inside a synchronized update (mode 2026) that is when the update
ends, so the hint may come anywhere in it, such as in the middle of the caret's
line; it stays attached to its cell if later output scrolls. Without
synchronized updates the hint MUST be the last thing in the frame.

A program MUST send a hint with every frame that changes the field, the caret,
or `n`. Frames that change none of these need no hint.

A count that is too low is worse than none: the terminal would keep showing
keys that are long gone. A terminal SHOULD ignore an `n` that leaves out input
it delivered more than about a second (and a round trip) before, and treat the
hint as one without `n` (4.4).

A program MUST NOT send hints for input that is not shown as typed, such as
passwords. If such a field takes the focus, it MUST send `-` first. It MUST also
send `-` before it lets another program use the terminal.

### 3.3 Ops

| Op | Key | Effect |
|---|---|---|
| `i` | a printable character not in `x` | Insert before the caret. The `a` cells after it move right. |
| `b` | Backspace | Erase the character before the caret. |
| `d` | Delete | Erase the character at the caret. |
| `m` | Left, Right | Move the caret by one character within `b` and `a`. |
| `e` | Home, End | Move the caret to the start or end of `b` and `a`. |
| `r` | a printable character not in `x` | Overwrite the character at the caret, or append. Not together with `i`. |

An op is in the list only if the key does *that and nothing the user would see
as wrong*. Opening a completion menu as well as inserting is fine: the insert is
right, and the menu comes a round trip later. Inserting a pair `()` for `(` is
not fine: put `(` in `x`.

`b` and `a` limit the ops. If Backspace at some point does more than erase one
character (a paste marker, an indent), the program ends `b` there.

**Word wrap.** Only the caret's row is predicted, so an op is allowed only while
no text moves between rows. In a field that wraps words:

- On a row that another row of the same line follows, leave out `b` and `d`:
  the next row's first word may come up. A space at the end of the row counts in
  `a`, even if it is not drawn.
- On a row that continues a line, the first word goes to the row above if it gets
  shorter. With the caret in that word or at either end of it, leave out `b` and
  `d`; past it, end `b` there. With the caret before or inside it, put the space
  (and any other character that allows a break) in `x`.
- With the caret at the start of such a row and no space before it, send no hint:
  the next letter belongs to the word above, and may bring it down.
- Leave out `e` if Home and End go to the ends of the line and not of the row.

**Scrolling.** The same goes for a field that scrolls sideways: end `w`, `b` and
the ops where the text would scroll. Many scroll some cells before the edge.

A character that starts a longer key sequence (`jk` for Escape) goes in `x` too.
So does one that the program draws differently until more text follows, such as
a marked space at the end of a line.

On insert, cells of the field after the text are blank fill. If they hold
something else (placeholder text, an inline suggestion) the terminal blanks
them, so a placeholder needs no special case: it is a field with `b=0:a=0`. While
the predicted text and caret are the same as the real ones, it draws nothing.

### 3.4 Off: `OSC 7600 ; - ST` (program to terminal)

There is no caret to predict at. The program sends it when a field loses focus,
when a mode without text entry starts, and before it exits.

## 4. Terminal behavior

### 4.1 Keys

The terminal keeps the input it has sent since the oldest `n` it may still need,
with byte offsets. It MAY limit how much (64 KiB is plenty); when input is
dropped it predicts nothing until the next hint.

A key is classified by what the user pressed, not by its encoding, so legacy
and kitty encodings act the same. Key releases, focus reports and the
terminal's replies to queries are no-ops: they count as input but do not stop a
prediction.

### 4.2 Predict

Start at the frame the last hint ended, with its caret, `b`, `a` and `w`. Apply
each key with an offset past `n`, in order. Stop at the first key that

- is not allowed by `o`, or is in `x`,
- would move or erase past `b` or `a`,
- would make the text reach past `w` (`a + new width >= w` for an insert), or
- the terminal cannot measure (combining input, an unfinished sequence).

Keys after a stop are not applied until a later hint covers the key that
stopped it: what it did is not known. Draw the result over the real screen and
place the caret. The prediction is never written into the terminal's own
screen state, scrollback or selection.

### 4.3 Reconcile

On a new hint, drop the old prediction and predict again from the new frame and
its `n`. There is no per-character confirmation and nothing to time out. If the
result is the same as what is shown, nothing changes on screen.

Drawing SHOULD wait for the end of a synchronized update.

### 4.4 Hints without `n`

Some programs cannot see their input as bytes (an editor plugin, for example).
They leave out `n`. The terminal then finds how far the program has got by
content: it takes the smallest number of keys, past those already counted, whose
prediction gives the new frame's text on that row, with the caret in the same
column. The column matters where `b` leaves out text, such as an indent.

If none does, a terminal that has a part on the program's side of the network
uses the input that part had delivered when the frame was written. Any other
terminal draws nothing until a hint matches, or arrives after no key has been
sent for a second and a round trip.

A key the program ignores gives no new frame, so nothing would take its
prediction back. A terminal MUST drop keys that no hint has accounted for within
a time it chooses. A second and a round trip is enough; a part on the program's
side can leave out the round trip.

This is a guess, and can be wrong for repeated characters. Programs that can
count SHOULD count. If counting would take much code, leaving out `n` is a fair
choice: the main cost is that an ignored key shows for longer.

### 4.5 When a hint ends

A hint is dead after

- the next hint or `-`,
- a change to any cell of its row between `b` cells before the caret and `w`
  cells from it, by output after the hint,
- a scroll, screen switch or resize that moves that row,
- a full reset (RIS) or soft reset (DECSTR),
- the program that sent it no longer being in the foreground, if the terminal
  can tell.

Spinners, clocks and streamed output elsewhere on the screen do not end it.

**While the cursor is not at the caret, a terminal MUST NOT draw a prediction**,
even if the hint is alive. A program that starts another and forgets `-`, or
crashes, leaves its last hint behind; if the other one asks for a password, the
cursor is at that prompt, and what is typed must not appear at the old caret.

### 4.6 Presentation

Predicted text SHOULD look like real text. A terminal MAY mark text that has
waited unusually long (several seconds) so the user knows the link is down.

A terminal on a fast link gains nothing and MAY draw no predictions, but SHOULD
still answer `?`, since the link can change during a session.

## 5. Things in between

A program between the two (tmux, a session server) is a terminal to the program
inside it and a program to the terminal outside. It either

- answers `?` itself and sends its own hints outward with its own counts, or
- does not answer, and drops 7600 in both directions.

It MUST NOT pass hints through unchanged if it changes input bytes or screen
positions.

## 6. Security

- A hint reveals nothing that is not on the screen: only cell counts.
- A hostile program can only make the terminal draw the user's own typing, for
  at most a round trip, within the program's own row. It could do that anyway.
- The danger is showing typed secrets. A program that crashes with a live hint
  or starts another may leave the hint alive at a password prompt. Terminals
  MUST apply 4.5, above all the rule about the cursor. A terminal that can see
  the tty MUST also not predict while echo is off and line input on, whether or
  not the program sends hints.
- The reply is a constant. It contains nothing a program can choose.

## 7. Open questions

1. **Wrapping.** Prediction stops for a round trip when typing passes the end of
   a row. Word wrap could be described with a wrap column and rule.
2. **Word ops** (`ctrl-w`, `alt-b`). Word boundaries differ between programs.
3. **Submit.** Enter in a chat box often clears the field; a `submit clears` op
   would allow typing ahead.

## 8. Related work

- [mosh](https://mosh.org) introduced prediction by guessing, with no help from
  programs.
- [pi-editor-hints](https://github.com/sacheendra/pi-editor-hints) (OSC 7502)
  has the same idea for one program, pi: it sends the caret, the text around it
  and a count of keys, and the terminal knows how pi's editor behaves. This
  protocol describes the behavior instead, so the terminal needs to know nothing
  about the program, and the text stays on the screen.

## Appendix: a minimal sender

    at start:       write "\e]7600;?\e\\"
    on the reply:   n = 0; on = true
    on each input:  n += number of bytes, once handled
    end of frame:   move cursor to caret; set SGR as for typed text
                    if on: write "\e]7600;n={n}:b={before}:a={after}:w={room}\e\\"
    on blur/exit:   write "\e]7600;-\e\\"
