import type { Node as PMNode } from "prosemirror-model";
import { merge3 } from "../diff/merge";
import { diffText, type TextEdit } from "../diff/text";
import { isDefinition, parseBlocks, type Parsed } from "../markdown/parse";
import { schema } from "../markdown/schema";
import { serialize } from "../markdown/serialize";
import { toPM as spansToPM, toSrc, type Span } from "../markdown/spans";
import { toPM } from "../markdown/topm";

/**
 * One top-level block of the document: the editor node, and the exact source
 * text it stands for. A block whose src is empty is an empty paragraph, which
 * exists in the editor only.
 */
export interface Block {
  node: PMNode;
  src: string;
  /** Source between this block and the next. */
  gap: string;
  spans: Span[] | null;
  /** True for a block made by an edit that has no earlier form to keep. */
  fresh?: boolean;
  definition?: boolean;
}

const BLANK_LINE = /\n[ \t]*\n/;

function textOf(blocks: Block[]): string {
  let out = "";
  for (const b of blocks) out += b.src + b.gap;
  return out;
}

function emptyBlock(): Block {
  return { node: schema.nodes.paragraph.create(), src: "", gap: "", spans: [] };
}

/**
 * Keeps the editor document and the markdown source in step.
 *
 * The source is the truth: it is what the CRDT holds and what is on disk.
 * The model splits it into top-level blocks, each with its editor node, so
 * that an edit to one block rewrites that block's source and no other, and a
 * change to the source rebuilds only the nodes it touches.
 */
export class DocModel {
  head = "";
  blocks: Block[] = [];
  doc: PMNode;
  /** Blocks changed locally and not yet checked against a fresh parse. */
  private touched = new Set<Block>();

  constructor(source: string) {
    const parsed = parseBlocks(source);
    this.head = parsed.head;
    this.blocks = parsed.blocks.map((p) => convert(p));
    if (this.blocks.length === 0) this.blocks = [emptyBlock()];
    this.doc = this.build();
  }

  get source(): string {
    return this.head + textOf(this.blocks);
  }

  private build(): PMNode {
    return schema.nodes.doc.create(
      null,
      this.blocks.map((b) => b.node),
    );
  }

  private definitions(): string[] {
    return this.blocks.filter((b) => b.definition).map((b) => b.src);
  }

  private offsetOf(index: number): number {
    let at = this.head.length;
    for (let i = 0; i < index; i++) at += this.blocks[i].src.length + this.blocks[i].gap.length;
    return at;
  }

  /**
   * Takes a document the user has edited and returns the edits that bring
   * the source in line with it. Blocks the user did not touch are found by
   * identity and contribute nothing.
   */
  update(next: PMNode): TextEdit[] {
    const old = this.doc;
    if (old === next) return [];
    const on = old.childCount;
    const nn = next.childCount;
    let p = 0;
    while (p < on && p < nn && old.child(p) === next.child(p)) p++;
    let s = 0;
    while (s < on - p && s < nn - p && old.child(on - 1 - s) === next.child(nn - 1 - s)) s++;

    // The region starts one block early: that block's gap may have to change.
    const from = Math.max(0, p - 1);
    const eofGap = this.eofGap();
    const before = textOf(this.blocks.slice(from, on - s));
    const nodes: PMNode[] = [];
    for (let i = p; i < nn - s; i++) nodes.push(next.child(i));
    const mid = this.rebuild(this.blocks.slice(p, on - s), nodes);
    const start = this.offsetOf(from);
    this.blocks.splice(p, on - s - p, ...mid);
    this.fixGaps(from, p + mid.length, eofGap);
    // The neighbours are checked too: removing or adding a block can change
    // how the ones beside it read.
    for (const b of this.blocks.slice(from, p + mid.length + 1)) this.touched.add(b);
    this.doc = next;
    const after = textOf(this.blocks.slice(from, p + mid.length));
    return diffText(before, after).map((e) => refine(before, e, start));
  }

  private eofGap(): string {
    for (let i = this.blocks.length - 1; i >= 0; i--) if (this.blocks[i].src !== "") return this.blocks[i].gap;
    return "\n";
  }

  /** Makes blocks for the changed nodes, reusing what the old ones can give. */
  private rebuild(old: Block[], nodes: PMNode[]): Block[] {
    const byNode = new Map(old.map((b) => [b.node, b] as const));
    const paired = old.length === nodes.length;
    return nodes.map((node, i) => {
      const same = byNode.get(node);
      if (same) return same;
      // An edit in place keeps its block's formatting and gap. A split or a
      // join keeps the formatting of the first block and the gap of the last.
      const basis = paired ? old[i] : i === 0 ? old[0] : undefined;
      const last = i === nodes.length - 1 ? old[old.length - 1] : undefined;
      const fresh = !paired || !basis || basis.src === "";
      const gap = (paired ? basis?.gap : last?.gap) ?? "\n\n";
      return { node, src: this.produce(basis, node), gap, spans: null, fresh };
    });
  }

  /**
   * The source for an edited node. Serializing writes the editor's own
   * style, which would restyle the whole block; so the user's change is
   * worked out in that style and applied to the block's original text.
   * If the result does not read back as the node, the plain serialization
   * is used: correct beats pretty.
   */
  private produce(basis: Block | undefined, node: PMNode): string {
    const plain = serialize(node);
    if (!basis || basis.src === "") return plain;
    const base = serialize(basis.node);
    if (base === basis.src) return plain;
    const merged = merge3(base, basis.src, plain, "theirs");
    return this.reads(merged, node) ? merged : plain;
  }

  private reads(src: string, node: PMNode): boolean {
    const parsed = parseBlocks(src, this.definitions()).blocks;
    return parsed.length === 1 && parsed[0].src === src && convert(parsed[0]).node.eq(node);
  }

  /**
   * Sets the gaps of blocks [from, to) after an edit. Blocks need a blank
   * line between them unless they had none to begin with, an empty
   * paragraph takes no space, and the last block ends the file the way the
   * file ended before.
   */
  private fixGaps(from: number, to: number, eofGap: string): void {
    for (let i = from; i < to; i++) {
      const b = this.blocks[i];
      if (b.src === "") {
        b.gap = "";
        continue;
      }
      const next = this.blocks.slice(i + 1).find((n) => n.src !== "");
      if (!next) {
        if (b.fresh || BLANK_LINE.test(b.gap)) b.gap = eofGap;
        continue;
      }
      if (!BLANK_LINE.test(b.gap) && (b.fresh || next.fresh || !b.gap.includes("\n"))) b.gap = "\n\n";
    }
    for (let i = from; i < to; i++) delete this.blocks[i].fresh;
  }

  /**
   * Takes new source and returns the document for it, or null if nothing
   * changed. Only a window of blocks around the change is parsed again; the
   * window grows until the blocks at its edges come out as they were, which
   * shows the change did not reach past them.
   */
  remote(source: string): PMNode | null {
    const old = this.source;
    if (old === source) return null;
    let a = 0;
    const max = Math.min(old.length, source.length);
    while (a < max && old.charCodeAt(a) === source.charCodeAt(a)) a++;
    let z = 0;
    while (z < max - a && old.charCodeAt(old.length - 1 - z) === source.charCodeAt(source.length - 1 - z)) z++;
    const [p, s] = this.untouched(a, old.length - z);
    const defs = this.definitions();
    const n = this.blocks.length;
    for (let extra = 1; ; extra *= 2) {
      const lo = Math.max(0, p - extra);
      const hi = Math.min(n, n - s + extra);
      const whole = lo === 0 && hi === n;
      const start = lo === 0 ? 0 : this.offsetOf(lo);
      const end = hi === n ? source.length : this.offsetOf(hi) + (source.length - old.length);
      const parsed = parseBlocks(source.slice(start, end), whole ? [] : defs);
      const merged = this.splice(lo, hi, parsed.blocks, p - lo, hi - (n - s), whole);
      if (!merged) continue;
      if (lo === 0) this.head = parsed.head;
      break;
    }
    if (!sameList(defs, this.definitions())) this.reparseAll(source);
    if (this.blocks.length === 0) this.blocks = [emptyBlock()];
    this.doc = this.build();
    return this.doc;
  }

  /**
   * How many blocks at the start end before offset a, and how many at the
   * end start at or after offset b, of the current source.
   */
  private untouched(a: number, b: number): [number, number] {
    let at = this.head.length;
    let p = 0;
    const starts: number[] = [];
    for (const blk of this.blocks) {
      starts.push(at);
      at += blk.src.length + blk.gap.length;
      if (at <= a && p === starts.length - 1) p++;
    }
    let s = 0;
    while (s < this.blocks.length - p && starts[this.blocks.length - 1 - s] >= b) s++;
    return [p, s];
  }

  /**
   * Replaces blocks [lo, hi) with the parsed ones, keeping old blocks at
   * both ends where the parse reproduced them. Returns false, changing
   * nothing, if fewer than lead or trail blocks were reproduced, unless the
   * window is the whole document.
   */
  private splice(lo: number, hi: number, parsed: Parsed[], lead: number, trail: number, whole: boolean): boolean {
    const old = this.blocks.slice(lo, hi);
    const front = matchEnds(old, parsed, 1);
    const back = matchEnds(old.slice(front.old), parsed.slice(front.parsed), -1);
    if (!whole && (front.old < lead || back.old < trail)) return false;
    const fresh = parsed.slice(front.parsed, parsed.length - back.parsed).map((b) => convert(b));
    const kept = [...old.slice(0, front.old), ...fresh, ...old.slice(old.length - back.old)];
    for (const [block, gap] of [...front.gaps, ...back.gaps]) block.gap = gap;
    this.blocks.splice(lo, hi - lo, ...kept);
    return true;
  }

  private reparseAll(source: string): void {
    const parsed = parseBlocks(source);
    this.head = parsed.head;
    const old = this.blocks;
    this.blocks = parsed.blocks.map((p, i) => {
      const made = convert(p);
      const was = old[i];
      return was && was.src === made.src && was.gap === made.gap && was.node.eq(made.node) ? was : made;
    });
  }

  /** Points the blocks at the nodes of a document equal to this.doc. */
  adopt(doc: PMNode): void {
    doc.forEach((node, _, i) => {
      if (this.blocks[i]) this.blocks[i].node = node;
    });
    this.doc = doc;
  }

  /**
   * Checks blocks edited since the last check against a fresh parse of
   * their source, and returns a corrected document if the editor has drifted
   * from what the source says. skip is the index of a block to leave alone:
   * the one being typed in, which may be in a state markdown cannot hold.
   */
  verify(skip: number): PMNode | null {
    const indexes = [...this.touched].map((b) => this.blocks.indexOf(b)).filter((i) => i >= 0);
    this.touched.clear();
    if (indexes.length === 0) return null;
    const lo = Math.max(0, Math.min(...indexes) - 1);
    const hi = Math.min(this.blocks.length, Math.max(...indexes) + 2);
    if (skip >= lo && skip < hi) {
      for (const i of indexes) this.touched.add(this.blocks[i]);
      return null;
    }
    const start = this.offsetOf(lo);
    const end = this.offsetOf(hi);
    const parsed = parseBlocks(this.source.slice(start, end), this.definitions()).blocks;
    const real = this.blocks.slice(lo, hi).filter((b) => b.src !== "");
    const agrees =
      parsed.length === real.length && parsed.every((p, i) => p.src === real[i].src && convert(p).node.eq(real[i].node));
    if (agrees) return null;
    const kept = parsed.map((p) => convert(p));
    if (lo === 0 && kept.length > 0) this.head = this.source.slice(0, parsed[0].start);
    this.blocks.splice(lo, hi - lo, ...kept);
    if (this.blocks.length === 0) this.blocks = [emptyBlock()];
    this.doc = this.build();
    return this.doc;
  }

  private spans(b: Block): Span[] {
    if (b.spans) return b.spans;
    const parsed = parseBlocks(b.src, this.definitions()).blocks;
    b.spans = parsed.length === 1 ? toPM(parsed[0].node, b.src, 0).spans : [];
    return b.spans;
  }

  /** The index of the top-level block containing an editor position. */
  blockAt(pos: number): number {
    let at = 0;
    for (let i = 0; i < this.blocks.length; i++) {
      at += this.blocks[i].node.nodeSize;
      if (pos < at) return i;
    }
    return this.blocks.length - 1;
  }

  /** The source offset for an editor position. */
  toSource(pos: number, bias: -1 | 1): number {
    let pm = 0;
    let src = this.head.length;
    for (const b of this.blocks) {
      const size = b.node.nodeSize;
      if (pos <= pm + size) return src + toSrc(this.spans(b), pos - pm, bias, b.src.length);
      pm += size;
      src += b.src.length + b.gap.length;
    }
    return src;
  }

  /** The editor ranges that show source [lo, hi). */
  toEditor(lo: number, hi: number): [number, number][] {
    const out: [number, number][] = [];
    let pm = 0;
    let src = this.head.length;
    for (const b of this.blocks) {
      if (src >= hi) break;
      if (src + b.src.length > lo) {
        for (const [a, z] of spansToPM(this.spans(b), lo - src, hi - src)) out.push([pm + a, pm + z]);
      }
      pm += b.node.nodeSize;
      src += b.src.length + b.gap.length;
    }
    return out;
  }
}

function convert(p: Parsed): Block {
  const made = toPM(p.node, p.src, p.start);
  return { node: made.node, src: p.src, gap: p.gap, spans: made.spans, definition: isDefinition(p.node) };
}

function sameList(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((x, i) => x === b[i]);
}

interface Matched {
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
function matchEnds(old: Block[], parsed: Parsed[], dir: 1 | -1): Matched {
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

/**
 * Narrows a word-level edit to the units that really differ, so typing a
 * letter into a word inserts one unit and does not replace the word. The
 * rest of the word keeps its identity in the CRDT, which is what lets a
 * comment anchored on it stay put. A surrogate pair is never split.
 */
function refine(old: string, e: TextEdit, shift: number): TextEdit {
  const removed = old.slice(e.pos, e.pos + e.del);
  let a = 0;
  const max = Math.min(removed.length, e.ins.length);
  while (a < max && removed.charCodeAt(a) === e.ins.charCodeAt(a)) a++;
  if (a > 0 && isHigh(removed.charCodeAt(a - 1))) a--;
  let z = 0;
  while (z < max - a && removed.charCodeAt(removed.length - 1 - z) === e.ins.charCodeAt(e.ins.length - 1 - z)) z++;
  if (z > 0 && isLow(removed.charCodeAt(removed.length - z))) z--;
  return { pos: shift + e.pos + a, del: e.del - a - z, ins: e.ins.slice(a, e.ins.length - z) };
}

function isHigh(c: number): boolean {
  return c >= 0xd800 && c <= 0xdbff;
}

function isLow(c: number): boolean {
  return c >= 0xdc00 && c <= 0xdfff;
}
