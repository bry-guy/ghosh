# local-echo-hints

Zero-dependency sender for [Local Echo Hints](../../spec/local-echo-hints.md) (`OSC 7600`), allowing supporting terminals to predict typing locally over high-latency connections.

## Usage

```js
import { createHints } from "local-echo-hints";

const hints = createHints();
hints.start();

process.stdin.on("data", (data) => {
  if (hints.isReply(data)) {
    render();
    return;
  }
  handleInput(data);
  render();
});

function render() {
  const seq = hints.hint({
    before: caretCol,
    after: textWidth - caretCol,
    room: fieldWidth - caretCol,
    ops: "ibmde",
  });
  process.stdout.write(`\x1b[?2026h${drawField()}${placeCaret()}${seq}\x1b[?2026l`);
}
```

## API

### `createHints({ input = process.stdin, output = process.stdout })`

Returns a hints controller:

- `start()`: writes `OSC 7600 ; ? ST` to `output`, prepends a `'data'` listener on `input`, and begins counting input bytes immediately after the `OSC 7600 ; v=1 ST` reply. Call again after shell-outs or `SIGCONT` to re-mark input.
- `supported`: `true` once a valid reply has been received and before `stop()`.
- `hint({ before = 0, after = 0, room, ops, not, caret })`: returns the `OSC 7600` hint sequence including `n=<bytes>`, or `""` when unsupported.
- `off()`: returns `OSC 7600 ; - ST`, or `""` when unsupported.
- `isReply(data)`: returns `true` when `data` is the terminal's `OSC 7600` reply chunk so the application can ignore it.
- `stop()`: removes the input listener, writes `OSC 7600 ; - ST` if supported, and resets state.
