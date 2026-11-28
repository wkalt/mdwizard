import { diffSlices } from "./myers";

/** At pos of the old text, remove del units and insert ins. */
export interface TextEdit {
  pos: number;
  del: number;
  ins: string;
}

const WORD = /[\p{L}\p{N}_]/u;

function kind(ch: string): number {
  if (ch === " " || ch === "\t") return 2;
  return WORD.test(ch) ? 1 : 0;
}

/**
 * Splits text for word-granular diffing: a run of letters and digits is one
 * token, a run of spaces or tabs is one token, anything else is a token per
 * code point. Iterating by code point keeps a surrogate pair in one token, so
 * no edit ever splits one.
 */
export function tokens(s: string): string[] {
  const out: string[] = [];
  let cur = "";
  let curKind = 0;
  for (const ch of s) {
    const k = kind(ch);
    if (k !== 0 && k === curKind) {
      cur += ch;
      continue;
    }
    if (cur) out.push(cur);
    cur = ch;
    curKind = k;
    if (k === 0) {
      out.push(cur);
      cur = "";
    }
  }
  if (cur) out.push(cur);
  return out;
}

/** Splits text into lines, each keeping its newline. */
export function lines(s: string): string[] {
  const out: string[] = [];
  let at = 0;
  while (at < s.length) {
    const nl = s.indexOf("\n", at);
    const end = nl < 0 ? s.length : nl + 1;
    out.push(s.slice(at, end));
    at = end;
  }
  return out;
}

function words(a: string, b: string, base: number, out: TextEdit[]): void {
  const ta = tokens(a);
  const tb = tokens(b);
  let pos = base;
  let ai = 0;
  for (const e of diffSlices(ta, tb)) {
    for (; ai < e.a0; ai++) pos += ta[ai].length;
    let del = 0;
    for (; ai < e.a1; ai++) del += ta[ai].length;
    out.push({ pos, del, ins: tb.slice(e.b0, e.b1).join("") });
    pos += del;
  }
}

/**
 * Diffs two texts at word granularity. Lines are diffed first and only the
 * changed ranges are tokenised, so cost follows the size of the change.
 */
export function diffText(a: string, b: string): TextEdit[] {
  const la = lines(a);
  const lb = lines(b);
  const out: TextEdit[] = [];
  let pos = 0;
  let ai = 0;
  for (const e of diffSlices(la, lb)) {
    for (; ai < e.a0; ai++) pos += la[ai].length;
    words(la.slice(e.a0, e.a1).join(""), lb.slice(e.b0, e.b1).join(""), pos, out);
  }
  return out;
}

/** Returns old with the edits applied. */
export function applyEdits(old: string, edits: TextEdit[]): string {
  let out = "";
  let at = 0;
  for (const e of edits) {
    out += old.slice(at, e.pos) + e.ins;
    at = e.pos + e.del;
  }
  return out + old.slice(at);
}
