import type { Parsed } from "../markdown/parse";
import type { Block } from "./block";

export interface Matched {
  old: number;
  parsed: number;
  /** The gap each reproduced block has in the new text. */
  gaps: [Block, string][];
}

/**
 * Counts how many old blocks, from one end, the parse reproduced. A block is
 * reproduced when the parse found a block with the same source in its place;
 * the gap after it may have changed. Empty paragraphs have no source and are
 * not in the parse; they are passed over and kept where they are.
 */
export function matchEnds(old: Block[], parsed: Parsed[], dir: 1 | -1): Matched {
  let o = 0;
  let q = 0;
  const gaps: [Block, string][] = [];
  const at = <T>(list: T[], i: number) => (dir === 1 ? list[i] : list[list.length - 1 - i]);
  while (o < old.length) {
    const b = at(old, o);
    if (b.src === "") {
      o++;
      continue;
    }
    const p = q < parsed.length ? at(parsed, q) : undefined;
    if (!p || p.src !== b.src) break;
    gaps.push([b, p.gap]);
    o++;
    q++;
  }
  // Empty paragraphs with nothing matched beyond them stay with the
  // unmatched middle, so they are not kept on the strength of nothing.
  while (o > 0 && at(old, o - 1).src === "" && q === 0) o--;
  return { old: o, parsed: q, gaps };
}
