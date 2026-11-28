import type { TextEdit } from "../diff/text";

/**
 * Narrows a word-level edit to the units that really differ, so typing a
 * letter into a word inserts one unit and does not replace the word. The
 * rest of the word keeps its identity in the CRDT, which is what lets a
 * comment anchored on it stay put. A surrogate pair is never split.
 */
export function refine(old: string, e: TextEdit, shift: number): TextEdit {
  const removed = old.slice(e.pos, e.pos + e.del);
  let a = 0;
  const max = Math.min(removed.length, e.ins.length);
  while (a < max && removed.charCodeAt(a) === e.ins.charCodeAt(a)) a++;
  if (a > 0 && isHigh(removed.charCodeAt(a - 1))) a--;
  let z = 0;
  while (z < max - a && removed.charCodeAt(removed.length - 1 - z) === e.ins.charCodeAt(e.ins.length - 1 - z)) z++;
  if (z > 0 && isLow(removed.charCodeAt(removed.length - z))) z--;
  // A couple of shared letters is chance; see narrow in internal/diff.
  if ((a + z) * 2 < max) return { ...e, pos: shift + e.pos };
  return { pos: shift + e.pos + a, del: e.del - a - z, ins: e.ins.slice(a, e.ins.length - z) };
}

function isHigh(c: number): boolean {
  return c >= 0xd800 && c <= 0xdbff;
}

function isLow(c: number): boolean {
  return c >= 0xdc00 && c <= 0xdfff;
}
