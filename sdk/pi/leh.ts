/**
 * Local Echo Hints (OSC 7600) for pi: lets the terminal draw typing at once
 * over a slow link. Spec: ../../spec/local-echo-hints.md
 *
 * pi -e leh.ts, or copy to ~/.pi/agent/extensions/.
 */
import { CustomEditor, type ExtensionAPI } from "@earendil-works/pi-coding-agent";
import { CURSOR_MARKER, visibleWidth } from "@earendil-works/pi-tui";

const ASK = "\x1b]7600;?\x1b\\";
const OFF = "\x1b]7600;-\x1b\\";
const REPLY = /\x1b\]7600;v=\d+(?:\x1b\\|\x07)/;
const REPLIES = new RegExp(REPLY, "g");
// Backspace deletes one of these as a unit.
const PASTE = /\[paste #\d+[^\]]*\]/g;

const strip = (s: string) =>
	s.replace(/\x1b\[[0-9;:?]*[ -/]*[@-~]|\x1b[\]_P][^\x07\x1b]*(?:\x07|\x1b\\)/g, "");

let count = -1; // input bytes since the reply; -1 while the terminal is silent

function onData(data: string | Buffer) {
	const s = data.toString();
	const m = [...s.matchAll(REPLIES)].pop(); // the last one is the mark
	if (m) count = Buffer.byteLength(s.slice(m.index + m[0].length));
	else if (count >= 0) count += Buffer.byteLength(s);
}

class HintedEditor extends CustomEditor {
	render(width: number): string[] {
		const lines = super.render(width);
		if (count < 0 || !this.focused) return lines;
		const row = lines.findIndex((l) => l.includes(CURSOR_MARKER));
		if (row < 0) return lines;
		const line = lines[row];
		const at = line.indexOf(CURSOR_MARKER);

		const pad = Math.min(this.getPaddingX(), Math.max(0, Math.floor((width - 1) / 2)));
		const content = Math.max(1, width - pad * 2);
		const wrap = Math.max(1, content - (pad ? 0 : 1));

		const left = strip(line.slice(0, at)).slice(pad);
		const before = visibleWidth(left);
		const { line: l, col } = this.getCursor();
		const rest = (this.getLines()[l] ?? "").slice(col);
		const shown = visibleWidth(strip(line.slice(at)).trimEnd());
		const room = wrap + 1 - before;
		const after = visibleWidth(rest) < room ? visibleWidth(rest) : shown;

		const marker = [...left.matchAll(PASTE)].pop();
		const erasable = marker ? visibleWidth(left.slice(marker.index + marker[0].length)) : before;
		const ops = PASTE.test(rest) ? "ib" : "ibmde";
		PASTE.lastIndex = 0;

		const hint = `\x1b]7600;n=${count}:b=${erasable}:a=${after}:w=${room}:o=${ops}:c=${
			this.tui.getShowHardwareCursor() ? "t" : "r"
		}\x1b\\`;
		lines[row] = line.slice(0, at) + hint + line.slice(at);
		return lines;
	}
}

export default function (pi: ExtensionAPI) {
	let stop = () => {};
	pi.on("session_start", (_event, ctx) => {
		stop();
		if (!ctx.hasUI || !process.stdout.isTTY) return;
		process.stdin.prependListener("data", onData);
		const off = ctx.ui.onTerminalInput((data) => (REPLY.test(data) ? { consume: true } : undefined));
		ctx.ui.setEditorComponent((tui, theme, keys) => new HintedEditor(tui, theme, keys));
		process.stdout.write(ASK);
		stop = () => {
			process.stdin.removeListener("data", onData);
			off();
			if (count >= 0) process.stdout.write(OFF);
			count = -1;
			stop = () => {};
		};
	});
	pi.on("session_shutdown", () => stop());
}
