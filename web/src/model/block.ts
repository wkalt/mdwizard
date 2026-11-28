import type { Node as PMNode } from "prosemirror-model";
import { isDefinition, type Parsed } from "../markdown/parse";
import { schema } from "../markdown/schema";
import type { Span } from "../markdown/spans";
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

export const BLANK_LINE = /\n[ \t]*\n/;

export function textOf(blocks: Block[]): string {
  let out = "";
  for (const b of blocks) out += b.src + b.gap;
  return out;
}

export function emptyBlock(): Block {
  return { node: schema.nodes.paragraph.create(), src: "", gap: "", spans: [] };
}

/** Builds the block for a parsed piece of source. */
export function convert(p: Parsed): Block {
  const made = toPM(p.node, p.src, p.start);
  return { node: made.node, src: p.src, gap: p.gap, spans: made.spans, definition: isDefinition(p.node) };
}

export function sameList(a: string[], b: string[]): boolean {
  return a.length === b.length && a.every((x, i) => x === b[i]);
}
