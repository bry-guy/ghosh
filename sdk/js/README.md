# local-echo-hints for JavaScript

Sends [Local Echo Hints](../../spec/local-echo-hints.md). No dependencies.

```js
import { createHints } from "local-echo-hints";

const hints = createHints();
hints.start(); // asks the terminal; again after a shell-out or SIGCONT

process.stdin.on("data", (data) => {
  if (!hints.isReply(data)) handleInput(data);
  render();
});

function render() {
  const hint = hints.hint({
    before: caret, after: width - caret, room: fieldWidth - caret, ops: "ibmde",
  }); // "" if the terminal has no support
  process.stdout.write(`\x1b[?2026h${field()}${placeCaret()}${hint}\x1b[?2026l`);
}
```

`off()` is for when the field loses focus; `stop()` before exit. `not` lists
characters that do more than insert themselves, and `caret: "r"` says that you
draw the caret in reverse video. [example.js](example.js) is a whole program.
