import { createHints } from "./index.js";

function charWidth(ch) {
  const cp = ch.codePointAt(0);
  if (cp === undefined || cp < 0x20 || (cp >= 0x7f && cp < 0xa0)) return 0;
  if (
    (cp >= 0x0300 && cp <= 0x036f) ||
    (cp >= 0x1ab0 && cp <= 0x1aff) ||
    (cp >= 0x1dc0 && cp <= 0x1dff) ||
    (cp >= 0x20d0 && cp <= 0x20ff) ||
    (cp >= 0x200b && cp <= 0x200f) ||
    (cp >= 0xfe00 && cp <= 0xfe0f) ||
    (cp >= 0xfe20 && cp <= 0xfe2f)
  ) {
    return 0;
  }
  if (
    cp >= 0x1100 &&
    (cp <= 0x115f ||
      cp === 0x2329 ||
      cp === 0x232a ||
      (cp >= 0x2e80 && cp <= 0x303e) ||
      (cp >= 0x3040 && cp <= 0xa4cf && cp !== 0x303f) ||
      (cp >= 0xac00 && cp <= 0xd7a3) ||
      (cp >= 0xf900 && cp <= 0xfaff) ||
      (cp >= 0xfe10 && cp <= 0xfe19) ||
      (cp >= 0xfe30 && cp <= 0xfe6f) ||
      (cp >= 0xff00 && cp <= 0xff60) ||
      (cp >= 0xffe0 && cp <= 0xffe6) ||
      (cp >= 0x1f000 && cp <= 0x1fbff) ||
      (cp >= 0x20000 && cp <= 0x3fffd))
  ) {
    return 2;
  }
  return 1;
}

function sliceWidth(list, from, to) {
  let total = 0;
  for (let i = from; i < to; i++) {
    total += charWidth(list[i]);
  }
  return total;
}

const hints = createHints();
let chars = [];
let cursor = 0;
let scroll = 0;

function fieldWidth() {
  return Math.min(72, Math.max(10, (process.stdout.columns || 80) - 4));
}

function render() {
  const width = fieldWidth();
  if (cursor < scroll) scroll = cursor;
  while (scroll < cursor && sliceWidth(chars, scroll, cursor) >= width) {
    scroll++;
  }

  let visEnd = scroll;
  let used = 0;
  while (visEnd < chars.length) {
    const w = charWidth(chars[visEnd]);
    if (used + w > width) break;
    used += w;
    visEnd++;
  }

  const visible = chars.slice(scroll, visEnd).join("");
  const pad = " ".repeat(width - used);
  const bar = "─".repeat(width);
  const before = sliceWidth(chars, scroll, cursor);
  const after = sliceWidth(chars, cursor, visEnd);
  const room = width - before;

  let ops = "m";
  if (visEnd === chars.length) {
    ops = scroll === 0 ? "ibmde" : "ibmd";
  }

  const seq = hints.hint({ before, after, room, ops });
  const frame =
    "\x1b[?2026h" +
    `\x1b[m\x1b[A\r┌${bar}┐\x1b[K` +
    `\x1b[B\r│${visible}${pad}│\x1b[K` +
    `\x1b[B\r└${bar}┘\x1b[K` +
    `\x1b[A\x1b[${2 + before}G\x1b[m` +
    seq +
    "\x1b[?2026l";
  process.stdout.write(frame);
}

function cleanupAndExit() {
  hints.stop();
  process.stdout.write("\x1b[m\x1b[B\r\n");
  if (process.stdin.isTTY) {
    process.stdin.setRawMode(false);
  }
  process.stdin.pause();
  process.exit(0);
}

function handleInput(buf) {
  const str = buf.toString("utf8");
  let i = 0;
  while (i < str.length) {
    const ch = str[i];
    const code = ch.charCodeAt(0);

    if (code === 0x03) {
      cleanupAndExit();
      return;
    }
    if (code === 0x0d || code === 0x0a) {
      chars = [];
      cursor = 0;
      scroll = 0;
      i++;
      continue;
    }
    if (code === 0x7f || code === 0x08) {
      if (cursor > 0) {
        chars.splice(cursor - 1, 1);
        cursor--;
      }
      i++;
      continue;
    }
    if (code === 0x01) {
      cursor = 0;
      i++;
      continue;
    }
    if (code === 0x05) {
      cursor = chars.length;
      i++;
      continue;
    }
    if (code === 0x04) {
      if (cursor < chars.length) {
        chars.splice(cursor, 1);
      }
      i++;
      continue;
    }
    if (code === 0x1b) {
      const next = str[i + 1];
      if (next === "[" || next === "O") {
        let j = i + 2;
        if (next === "[") {
          while (j < str.length && (str.charCodeAt(j) < 0x40 || str.charCodeAt(j) > 0x7e)) {
            j++;
          }
        }
        const params = next === "[" ? str.slice(i + 2, j) : "";
        const final = str[j] || "";
        i = Math.min(str.length, j + 1);
        if (final === "D") {
          if (cursor > 0) cursor--;
        } else if (final === "C") {
          if (cursor < chars.length) cursor++;
        } else if (final === "H") {
          cursor = 0;
        } else if (final === "F") {
          cursor = chars.length;
        } else if (final === "~") {
          const num = params.split(";")[0];
          if (num === "3") {
            if (cursor < chars.length) chars.splice(cursor, 1);
          } else if (num === "1" || num === "7") {
            cursor = 0;
          } else if (num === "4" || num === "8") {
            cursor = chars.length;
          }
        }
        continue;
      }
      if (next === "]" || next === "P" || next === "_" || next === "^" || next === "X") {
        let j = i + 2;
        while (j < str.length) {
          if (str.charCodeAt(j) === 0x07) {
            j++;
            break;
          }
          if (str.charCodeAt(j) === 0x1b && str[j + 1] === "\\") {
            j += 2;
            break;
          }
          j++;
        }
        i = j;
        continue;
      }
      i += next ? 2 : 1;
      continue;
    }
    if (code >= 0x20) {
      const cp = str.codePointAt(i);
      const glyph = String.fromCodePoint(cp);
      i += glyph.length;
      if (charWidth(glyph) > 0) {
        chars.splice(cursor, 0, glyph);
        cursor++;
      }
      continue;
    }
    i++;
  }
}

if (process.stdin.isTTY) {
  process.stdin.setRawMode(true);
}
process.stdin.resume();

process.stdout.write("\r\n\r\n\x1b[A\r");
hints.start();
render();

process.stdin.on("data", (data) => {
  if (hints.isReply(data)) {
    render();
    return;
  }
  handleInput(data);
  render();
});

process.stdout.on("resize", render);
