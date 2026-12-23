export const ASK: "\x1b]7600;?\x1b\\";
export const OFF: "\x1b]7600;-\x1b\\";

export interface CreateHintsOptions {
  input?: NodeJS.EventEmitter;
  output?: { write(chunk: string): unknown };
}

export interface HintOptions {
  before?: number;
  after?: number;
  room: number;
  ops?: string;
  not?: string;
  caret?: "t" | "r";
}

export interface Hints {
  start(): void;
  readonly supported: boolean;
  hint(options: HintOptions): string;
  off(): string;
  isReply(data: string | Uint8Array): boolean;
  stop(): void;
}

export function createHints(options?: CreateHintsOptions): Hints;
