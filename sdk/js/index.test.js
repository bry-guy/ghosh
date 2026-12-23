import { EventEmitter } from "node:events";
import assert from "node:assert/strict";
import test from "node:test";
import { ASK, OFF, createHints } from "./index.js";

function makeIO() {
  const input = new EventEmitter();
  const writes = [];
  const output = {
    write(chunk) {
      writes.push(chunk);
      return true;
    },
  };
  return { input, output, writes };
}

test("unsupported before reply", () => {
  const { input, output, writes } = makeIO();
  const hints = createHints({ input, output });

  assert.equal(hints.supported, false);
  assert.equal(hints.hint({ before: 0, after: 0, room: 20 }), "");
  assert.equal(hints.off(), "");

  hints.start();
  assert.deepEqual(writes, [ASK]);
  assert.equal(hints.supported, false);

  input.emit("data", Buffer.from("abc"));
  assert.equal(hints.supported, false);
  assert.equal(hints.hint({ room: 20 }), "");
  assert.equal(hints.off(), "");

  hints.stop();
  assert.deepEqual(writes, [ASK]);
});

test("enables on reply and counts UTF-8 input bytes", () => {
  const { input, output, writes } = makeIO();
  const appChunks = [];
  input.on("data", (chunk) => {
    if (!hints.isReply(chunk)) appChunks.push(chunk);
  });

  const hints = createHints({ input, output });
  hints.start();

  input.emit("data", Buffer.from("\x1b]7600;v=1\x1b\\"));
  assert.equal(hints.supported, true);
  assert.equal(appChunks.length, 0);
  assert.equal(hints.hint({ room: 40 }), "\x1b]7600;n=0:b=0:a=0:w=40\x1b\\");
  assert.equal(hints.off(), OFF);

  input.emit("data", Buffer.from("hi"));
  assert.equal(hints.hint({ before: 2, after: 0, room: 38 }), "\x1b]7600;n=2:b=2:a=0:w=38\x1b\\");

  input.emit("data", Buffer.from("é"));
  assert.equal(hints.hint({ before: 3, after: 1, room: 37 }), "\x1b]7600;n=4:b=3:a=1:w=37\x1b\\");

  hints.stop();
  assert.equal(hints.supported, false);
  assert.equal(hints.hint({ room: 40 }), "");
  assert.equal(hints.off(), "");
  assert.deepEqual(writes, [ASK, OFF]);
});

test("counts bytes following reply in the same chunk", () => {
  const { input, output } = makeIO();
  const hints = createHints({ input, output });
  hints.start();

  const combined = Buffer.from("pre\x1b]7600;v=1\x1b\\hello");
  input.emit("data", combined);
  assert.equal(hints.supported, true);
  assert.equal(hints.isReply(combined), false);
  assert.equal(hints.hint({ before: 5, room: 20 }), "\x1b]7600;n=5:b=5:a=0:w=20\x1b\\");
});

test("handles reply split across chunks at every boundary", () => {
  const reply = Buffer.from("\x1b]7600;v=1\x1b\\");
  for (let split = 1; split < reply.length; split++) {
    const { input, output } = makeIO();
    const hints = createHints({ input, output });
    hints.start();

    input.emit("data", reply.subarray(0, split));
    assert.equal(hints.supported, false);

    const second = Buffer.concat([reply.subarray(split), Buffer.from("ok")]);
    input.emit("data", second);
    assert.equal(hints.supported, true);
    assert.equal(hints.hint({ before: 2, room: 10 }), "\x1b]7600;n=2:b=2:a=0:w=10\x1b\\");
  }
});

test("handles BEL-terminated and versioned replies and re-start", () => {
  const { input, output, writes } = makeIO();
  const hints = createHints({ input, output });
  hints.start();

  input.emit("data", Buffer.from("\x1b]7600;v=2:ext=1\x07a"));
  assert.equal(hints.supported, true);
  assert.equal(hints.hint({ before: 1, room: 10 }), "\x1b]7600;n=1:b=1:a=0:w=10\x1b\\");

  hints.start();
  assert.equal(hints.supported, false);
  assert.deepEqual(writes, [ASK, ASK]);

  input.emit("data", Buffer.from("ignored-before-reply"));
  assert.equal(hints.supported, false);

  input.emit("data", "\x1b]7600;v=1\x07");
  assert.equal(hints.supported, true);
  assert.equal(hints.hint({ room: 10 }), "\x1b]7600;n=0:b=0:a=0:w=10\x1b\\");
});

test("formats ops, not (base64 UTF-8), and caret", () => {
  const { input, output } = makeIO();
  const hints = createHints({ input, output });
  hints.start();
  input.emit("data", Buffer.from("\x1b]7600;v=1\x1b\\"));

  const seq = hints.hint({
    before: 3,
    after: 2,
    room: 9,
    ops: "ie",
    not: "([é",
    caret: "r",
  });
  const expectedNot = Buffer.from("([é", "utf8").toString("base64");
  assert.equal(seq, `\x1b]7600;n=0:b=3:a=2:w=9:o=ie:x=${expectedNot}:c=r\x1b\\`);

  const defaultCaret = hints.hint({ room: 5, caret: "t" });
  assert.equal(defaultCaret, "\x1b]7600;n=0:b=0:a=0:w=5\x1b\\");

  assert.throws(() => hints.hint({ room: -1 }), RangeError);
  assert.throws(() => hints.hint({ room: 5, ops: "ir" }), RangeError);
  assert.throws(() => hints.hint({ room: 5, caret: "x" }), RangeError);
});

test("isReply identifies valid replies and split reply chunks", () => {
  const { input, output } = makeIO();
  const hints = createHints({ input, output });

  assert.equal(hints.isReply("\x1b]7600;v=1\x1b\\"), true);
  assert.equal(hints.isReply(Buffer.from("\x1b]7600;v=1\x07")), true);
  assert.equal(hints.isReply("\x1b]7600;?\x1b\\"), false);
  assert.equal(hints.isReply("\x1b]7600;-\x1b\\"), false);
  assert.equal(hints.isReply("hello"), false);
  assert.equal(hints.isReply("\x1b"), false);

  const seen = [];
  input.on("data", (chunk) => {
    seen.push(hints.isReply(chunk));
  });
  hints.start();
  input.emit("data", Buffer.from("\x1b]7600;"));
  input.emit("data", Buffer.from("v=1\x1b\\"));
  input.emit("data", Buffer.from("x"));
  assert.deepEqual(seen, [true, true, false]);
});
