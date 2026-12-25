# Demos and measurements

| Run | Shows |
|---|---|
| `ghossh --local --lag 200ms nvim` | what it feels like; add `--no-predict` for what ssh feels like |
| `demo/compare.sh && demo/compare.py` | the tables below: ssh, mosh, ghossh |
| `demo/real.sh user@address` | the same over a real network |
| `demo/bench.sh` | ghossh alone, in one process, with a check of the whole screen |
| `demo/ssh_test.py host` | install, typing, network loss, resume, forwarding, exit codes |
| `bin/lehfuzz -mode vim demo/apps.sh nvim` | that random keys, typed ahead, never show a line the program wouldn't draw; see below |
| `demo/password_test.py` | that a hidden password is never drawn |

## Random keys

`lehfuzz` types random text, edits and commands over a slow link, some ahead of
the screen, and notes every row the user is shown. Each has to be one that the
program drew, in that session or when given the same keys slowly. Try it on your own
program, also with `-cols 40` (wrapping) and `-rtt 400ms -jitter 50ms -loss 0.05`.
A row it reports can still be right: a program that is behind may draw two keys
at once, and never show what was between.

## Method

Real `ssh`, `mosh` 1.4.0 and `ghossh`, each in a terminal emulated by
libghostty. A script types 41 characters, then makes 7 visible edits in the
middle of the line. **Draw** is from the key press until the character is on that
screen. **Confirm** is the same with prediction off: until the program's own
output is back. Three runs for each case.

Limits:

- The link in the tables is a relay on one machine. For ssh and ghossh (TCP) a lost packet is a
  stall; for mosh (UDP) it is really lost.
- Your terminal's own drawing time comes on top, the same for all three.
- Programs run side by side; a few percent is noise.
- "Hints: no" programs are unmodified. ghossh knows the prompts of common shells,
  Claude Code, Codex and agy. At any other prompt the first keys wait for a round
  trip, once.

## With and without hints

The same programs through ghossh. Without hints it has to guess, as it does for
bash. Keys drawn within 16 ms, typing:

| Program | Link | without | with |
|---|---|---:|---:|
| Emacs | 150 ms | 0% | 100% |
| Emacs | 400 ms, 5% loss | 0% | 100% |
| Neovim | 150 ms | 87% | 100% |
| Neovim | 400 ms, 5% loss | 75% | 100% |
| pi | 150 ms | 94% | 100% |
| pi | 400 ms, 5% loss | 81% | 100% |

## Over the internet

`demo/real.sh` from Seattle to an Oracle Cloud VM in Virginia (arm64), over
Tailscale. bash, 41 keys, three runs, median / p95 in ms:

| | Draw | Round trip |
|---|---:|---:|
| ssh | 64 / 65 | 64 / 65 |
| ghossh | 0 / 0 | 65 / 66 |

mosh isn't in it: its UDP ports are closed there. `demo/ssh_test.py` passes over the
same link.

## Results

**Keys drawn within 16 ms, typing**

| Program | Hints | Link | ssh | mosh | ghossh |
|---|---|---|---:|---:|---:|
| emacs | yes | 50 ms | 0% | 96% | 100% |
| emacs | yes | 150 ms | 0% | 92% | 100% |
| emacs | yes | 400 ms, 5% loss | 0% | 79% | 100% |
| js | yes | 50 ms | 0% | 58% | 100% |
| js | yes | 150 ms | 0% | 92% | 100% |
| js | yes | 400 ms, 5% loss | 0% | 78% | 100% |
| nvim | yes | 50 ms | 0% | 94% | 100% |
| nvim | yes | 150 ms | 0% | 91% | 100% |
| nvim | yes | 400 ms, 5% loss | 0% | 72% | 100% |
| pi | yes | 50 ms | 0% | 95% | 100% |
| pi | yes | 150 ms | 0% | 92% | 100% |
| pi | yes | 400 ms, 5% loss | 0% | 80% | 100% |
| agy | no | 50 ms | 0% | 95% | 100% |
| agy | no | 150 ms | 0% | 91% | 100% |
| agy | no | 400 ms, 5% loss | 0% | 80% | 100% |
| bash | no | 50 ms | 0% | 95% | 100% |
| bash | no | 150 ms | 0% | 90% | 100% |
| bash | no | 400 ms, 5% loss | 0% | 81% | 100% |
| claude | no | 50 ms | 0% | 96% | 100% |
| claude | no | 150 ms | 0% | 89% | 100% |
| claude | no | 400 ms, 5% loss | 0% | 78% | 100% |
| codex | no | 50 ms | 0% | 92% | 100% |
| codex | no | 150 ms | 0% | 91% | 100% |
| codex | no | 400 ms, 5% loss | 0% | 78% | 100% |

**Keys drawn within 16 ms, editing in the middle**

| Program | Hints | Link | ssh | mosh | ghossh |
|---|---|---|---:|---:|---:|
| emacs | yes | 50 ms | 0% | 100% | 100% |
| emacs | yes | 150 ms | 0% | 100% | 100% |
| emacs | yes | 400 ms, 5% loss | 0% | 100% | 100% |
| js | yes | 50 ms | 0% | 0% | 100% |
| js | yes | 150 ms | 0% | 100% | 100% |
| js | yes | 400 ms, 5% loss | 0% | 100% | 100% |
| nvim | yes | 50 ms | 0% | 100% | 100% |
| nvim | yes | 150 ms | 0% | 100% | 100% |
| nvim | yes | 400 ms, 5% loss | 0% | 100% | 100% |
| pi | yes | 50 ms | 0% | 100% | 100% |
| pi | yes | 150 ms | 0% | 100% | 100% |
| pi | yes | 400 ms, 5% loss | 0% | 100% | 100% |
| agy | no | 50 ms | 0% | 100% | 100% |
| agy | no | 150 ms | 0% | 100% | 100% |
| agy | no | 400 ms, 5% loss | 0% | 100% | 100% |
| bash | no | 50 ms | 0% | 100% | 100% |
| bash | no | 150 ms | 0% | 100% | 100% |
| bash | no | 400 ms, 5% loss | 0% | 100% | 100% |
| claude | no | 50 ms | 0% | 100% | 100% |
| claude | no | 150 ms | 0% | 100% | 100% |
| claude | no | 400 ms, 5% loss | 0% | 100% | 100% |
| codex | no | 50 ms | 0% | 100% | 100% |
| codex | no | 150 ms | 0% | 0% | 100% |
| codex | no | 400 ms, 5% loss | 0% | 100% | 100% |

**Time to draw, typing (p50 / p95 ms)**

| Program | Hints | Link | ssh | mosh | ghossh |
|---|---|---|---:|---:|---:|
| emacs | yes | 50 ms | 51 / 51 | 0 / 6 | 0 / 0 |
| emacs | yes | 150 ms | 152 / 153 | 0 / 108 | 0 / 0 |
| emacs | yes | 400 ms, 5% loss | 492 / 1143 | 0 / 510 | 0 / 0 |
| js | yes | 50 ms | 51 / 52 | 2 / 68 | 0 / 0 |
| js | yes | 150 ms | 152 / 152 | 0 / 117 | 0 / 0 |
| js | yes | 400 ms, 5% loss | 463 / 848 | 0 / 563 | 0 / 0 |
| nvim | yes | 50 ms | 51 / 52 | 0 / 26 | 0 / 0 |
| nvim | yes | 150 ms | 152 / 153 | 0 / 108 | 0 / 0 |
| nvim | yes | 400 ms, 5% loss | 462 / 861 | 0 / 1186 | 0 / 1 |
| pi | yes | 50 ms | 52 / 52 | 0 / 2 | 0 / 0 |
| pi | yes | 150 ms | 152 / 154 | 0 / 116 | 0 / 0 |
| pi | yes | 400 ms, 5% loss | 474 / 890 | 0 / 459 | 0 / 0 |
| agy | no | 50 ms | 60 / 68 | 0 / 10 | 0 / 0 |
| agy | no | 150 ms | 161 / 168 | 0 / 131 | 0 / 0 |
| agy | no | 400 ms, 5% loss | 480 / 863 | 0 / 464 | 0 / 0 |
| bash | no | 50 ms | 51 / 52 | 0 / 5 | 0 / 0 |
| bash | no | 150 ms | 152 / 152 | 0 / 150 | 0 / 0 |
| bash | no | 400 ms, 5% loss | 470 / 867 | 0 / 455 | 0 / 0 |
| claude | no | 50 ms | 52 / 52 | 0 / 3 | 0 / 0 |
| claude | no | 150 ms | 153 / 155 | 0 / 142 | 0 / 0 |
| claude | no | 400 ms, 5% loss | 457 / 860 | 0 / 499 | 0 / 0 |
| codex | no | 50 ms | 53 / 54 | 0 / 62 | 0 / 0 |
| codex | no | 150 ms | 154 / 156 | 0 / 119 | 0 / 1 |
| codex | no | 400 ms, 5% loss | 592 / 909 | 0 / 494 | 0 / 0 |

**Time to confirm, typing (p50 / p95 ms)**

| Program | Hints | Link | ssh | mosh | ghossh |
|---|---|---|---:|---:|---:|
| emacs | yes | 50 ms | 51 / 51 | 61 / 79 | 52 / 52 |
| emacs | yes | 150 ms | 152 / 153 | 192 / 240 | 152 / 156 |
| emacs | yes | 400 ms, 5% loss | 492 / 1143 | 652 / 783 | 495 / 904 |
| js | yes | 50 ms | 51 / 52 | 61 / 75 | 51 / 53 |
| js | yes | 150 ms | 152 / 152 | 198 / 236 | 152 / 154 |
| js | yes | 400 ms, 5% loss | 463 / 848 | 639 / 767 | 464 / 828 |
| nvim | yes | 50 ms | 51 / 52 | 61 / 77 | 52 / 52 |
| nvim | yes | 150 ms | 152 / 153 | 205 / 241 | 152 / 154 |
| nvim | yes | 400 ms, 5% loss | 462 / 861 | 644 / 766 | 485 / 881 |
| pi | yes | 50 ms | 52 / 52 | 61 / 78 | 52 / 52 |
| pi | yes | 150 ms | 152 / 154 | 198 / 240 | 153 / 153 |
| pi | yes | 400 ms, 5% loss | 474 / 890 | 650 / 773 | 468 / 817 |
| agy | no | 50 ms | 60 / 68 | 73 / 94 | 62 / 68 |
| agy | no | 150 ms | 161 / 168 | 209 / 273 | 163 / 168 |
| agy | no | 400 ms, 5% loss | 480 / 863 | 633 / 766 | 510 / 859 |
| bash | no | 50 ms | 51 / 52 | 61 / 79 | 51 / 53 |
| bash | no | 150 ms | 152 / 152 | 199 / 238 | 152 / 154 |
| bash | no | 400 ms, 5% loss | 470 / 867 | 656 / 758 | 584 / 999 |
| claude | no | 50 ms | 52 / 52 | 62 / 84 | 52 / 53 |
| claude | no | 150 ms | 153 / 155 | 202 / 244 | 153 / 155 |
| claude | no | 400 ms, 5% loss | 457 / 860 | 649 / 842 | 467 / 1078 |
| codex | no | 50 ms | 53 / 54 | 63 / 78 | 54 / 56 |
| codex | no | 150 ms | 154 / 156 | 203 / 242 | 154 / 156 |
| codex | no | 400 ms, 5% loss | 592 / 909 | 677 / 764 | 483 / 899 |
