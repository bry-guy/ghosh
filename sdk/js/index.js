export const ASK = "\x1b]7600;?\x1b\\";
export const OFF = "\x1b]7600;-\x1b\\";

const MAX_BODY = 1024;
const MAX_TAIL = MAX_BODY + 16;
const EMPTY = Buffer.alloc(0);

const PAIR = "[a-z]+=[A-Za-z0-9+/=._-]+";
const BODY = `(?:${PAIR}:)*v=\\d{1,18}(?::${PAIR})*`;
const REPLY_EXACT = new RegExp(`^\\x1b\\]7600;(${BODY})(?:\\x1b\\\\|\\x07)$`);
const REPLY_GLOBAL = new RegExp(`\\x1b\\]7600;(${BODY})(?:\\x1b\\\\|\\x07)`, "g");
const REPLY_PREFIX = /^\x1b(?:\](?:7(?:6(?:0(?:0(?:;(?:[A-Za-z0-9+/=._:-]*(?:\x1b)?)?)?)?)?)?)?)?$/;

function toBuffer(data) {
  if (Buffer.isBuffer(data)) return data;
  if (typeof data === "string") return Buffer.from(data, "utf8");
  if (ArrayBuffer.isView(data)) {
    return Buffer.from(data.buffer, data.byteOffset, data.byteLength);
  }
  throw new TypeError("data must be a string, Buffer, or Uint8Array");
}

function keepTail(buf) {
  if (buf.length === 0) return EMPTY;
  const slice = buf.length > MAX_TAIL ? buf.subarray(buf.length - MAX_TAIL) : buf;
  const esc = slice.indexOf(0x1b);
  if (esc < 0) return EMPTY;
  return Buffer.from(slice.subarray(esc));
}

function checkCells(name, value) {
  if (!Number.isInteger(value) || value < 0 || value > 65535) {
    throw new RangeError(`${name} must be an integer between 0 and 65535`);
  }
}

export function createHints({ input = process.stdin, output = process.stdout } = {}) {
  let count = -1;
  let listening = false;
  let awaiting = false;
  let tail = EMPTY;
  let lastChunk = null;
  let lastChunkIsReply = false;

  function onData(data) {
    lastChunk = data;
    lastChunkIsReply = false;
    const buf = toBuffer(data);
    if (buf.length === 0) return;

    const combined = tail.length > 0 ? Buffer.concat([tail, buf]) : buf;
    const str = combined.toString("latin1");

    REPLY_GLOBAL.lastIndex = 0;
    let coveredTo = 0;
    let pureReplies = true;
    let lastEnd = -1;
    let match;
    while ((match = REPLY_GLOBAL.exec(str)) !== null) {
      if (match[1].length > MAX_BODY) continue;
      if (match.index !== coveredTo) pureReplies = false;
      lastEnd = match.index + match[0].length;
      coveredTo = lastEnd;
    }

    if (lastEnd >= 0) {
      count = combined.length - lastEnd;
      awaiting = false;
      const rest = combined.subarray(lastEnd);
      const restStr = rest.toString("latin1");
      const restIsPrefix = rest.length >= 3 && restStr.startsWith("\x1b]7") && REPLY_PREFIX.test(restStr);
      if (pureReplies && (rest.length === 0 || restIsPrefix)) {
        lastChunkIsReply = true;
        if (restIsPrefix) awaiting = true;
      }
      tail = keepTail(rest);
      return;
    }

    if (count >= 0) {
      count += buf.length;
    }

    if (awaiting && combined.length >= 3 && str.startsWith("\x1b]7") && REPLY_PREFIX.test(str)) {
      lastChunkIsReply = true;
    }

    tail = keepTail(combined);
  }

  function start() {
    count = -1;
    awaiting = true;
    tail = EMPTY;
    lastChunk = null;
    lastChunkIsReply = false;
    if (listening) {
      input.removeListener("data", onData);
    }
    input.prependListener("data", onData);
    listening = true;
    output.write(ASK);
  }

  function stop() {
    if (listening) {
      input.removeListener("data", onData);
      listening = false;
    }
    const wasSupported = count >= 0;
    count = -1;
    awaiting = false;
    tail = EMPTY;
    lastChunk = null;
    lastChunkIsReply = false;
    if (wasSupported) {
      output.write(OFF);
    }
  }

  function hint({ before = 0, after = 0, room, ops, not, caret } = {}) {
    if (count < 0) return "";
    checkCells("before", before);
    checkCells("after", after);
    checkCells("room", room);

    let body = `n=${count}:b=${before}:a=${after}:w=${room}`;
    if (ops !== undefined) {
      if (typeof ops !== "string" || (ops.includes("i") && ops.includes("r"))) {
        throw new RangeError("ops must be a string and cannot combine 'i' and 'r'");
      }
      body += `:o=${ops}`;
    }
    if (not !== undefined && not !== "") {
      if (typeof not !== "string") {
        throw new TypeError("not must be a string");
      }
      body += `:x=${Buffer.from(not, "utf8").toString("base64")}`;
    }
    if (caret !== undefined) {
      if (caret !== "t" && caret !== "r") {
        throw new RangeError("caret must be 't' or 'r'");
      }
      if (caret === "r") {
        body += ":c=r";
      }
    }
    if (body.length > MAX_BODY) {
      throw new RangeError("hint body exceeds 1024 bytes");
    }
    return `\x1b]7600;${body}\x1b\\`;
  }

  function off() {
    return count < 0 ? "" : OFF;
  }

  function isReply(data) {
    if (data !== null && data !== undefined && data === lastChunk && lastChunkIsReply) {
      return true;
    }
    const str = toBuffer(data).toString("latin1");
    const match = REPLY_EXACT.exec(str);
    return match !== null && match[1].length <= MAX_BODY;
  }

  return {
    start,
    get supported() {
      return count >= 0;
    },
    hint,
    off,
    isReply,
    stop,
  };
}
