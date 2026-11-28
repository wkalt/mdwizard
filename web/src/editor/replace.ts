import type { Node as PMNode } from "prosemirror-model";
import type { Transaction } from "prosemirror-state";
import { diffSlices } from "../diff/myers";

/** A stretch of the new document that differs from the old, for marking. */
export type Range = [number, number];

/**
 * Turns the transaction's document into next with the smallest set of
 * replacements it can find: unchanged blocks are left alone, and inside a
 * changed paragraph only the characters that differ are replaced.
 *
 * That matters because positions are mapped through each replacement. With
 * one replacement spanning two changes, a cursor between them would be
 * thrown to the end of it; with one per change it stays where it is.
 *
 * Returns the changed ranges in the new document; empty if nothing changed.
 */
export function replaceDoc(tr: Transaction, next: PMNode): Range[] {
  const edits: Edit[] = [];
  const before = tr.doc;
  patch(tr, before, next, 0, edits);
  if (!tr.doc.eq(next)) {
    tr.replaceWith(0, tr.doc.content.size, next.content);
    return before.eq(next) ? [] : [[0, next.content.size]];
  }
  return ranges(edits);
}

// A replacement that was made: where in the old document, how much it
// removed and how much it put in.
interface Edit {
  at: number;
  removed: number;
  added: number;
}

// Changed stretches this close together are reported as one. A word that
// was retyped differs in several places; it reads better marked whole.
const NEAR = 3;

function ranges(edits: Edit[]): Range[] {
  let shift = 0;
  const out: Range[] = [];
  for (const e of [...edits].sort((a, b) => a.at - b.at)) {
    const from = e.at + shift;
    const last = out[out.length - 1];
    if (e.added > 0 && last && from - last[1] <= NEAR) last[1] = from + e.added;
    else if (e.added > 0) out.push([from, from + e.added]);
    shift += e.added - e.removed;
  }
  return out;
}

/**
 * Makes old's content equal to next's. pos is where old's content starts.
 * Children are handled last to first, so that a replacement never moves the
 * position of one still to be made.
 */
function patch(tr: Transaction, old: PMNode, next: PMNode, pos: number, edits: Edit[]): void {
  if (old.inlineContent && next.inlineContent) return patchInline(tr, old, next, pos, edits);
  const on = old.childCount;
  const nn = next.childCount;
  let p = 0;
  while (p < on && p < nn && same(old.child(p), next.child(p))) p++;
  let s = 0;
  while (s < on - p && s < nn - p && same(old.child(on - 1 - s), next.child(nn - 1 - s))) s++;
  const starts: number[] = [];
  let at = pos;
  old.forEach((child) => {
    starts.push(at);
    at += child.nodeSize;
  });
  starts.push(at);
  if (on - s - p !== nn - s - p) {
    const fresh: PMNode[] = [];
    for (let i = p; i < nn - s; i++) fresh.push(next.child(i));
    replace(tr, starts[p], starts[on - s], fresh, edits);
    return;
  }
  for (let i = on - s - 1; i >= p; i--) {
    const a = old.child(i);
    const b = next.child(i);
    if (same(a, b)) continue;
    if (a.sameMarkup(b) && !a.isLeaf) patch(tr, a, b, starts[i] + 1, edits);
    else if (!retype(tr, a, b, starts[i], edits)) replace(tr, starts[i], starts[i + 1], [b], edits);
  }
}

/**
 * Changes a text block into another kind (a paragraph into a heading, say)
 * without replacing it, so a cursor inside stays inside. The content is
 * patched while the block is of whichever type accepts both forms of it.
 */
function retype(tr: Transaction, a: PMNode, b: PMNode, at: number, edits: Edit[]): boolean {
  if (!a.isTextblock || !b.isTextblock) return false;
  if (a.type.validContent(b.content)) {
    patchInline(tr, a, b, at + 1, edits);
    tr.setNodeMarkup(at, b.type, b.attrs, b.marks);
    return true;
  }
  if (!b.type.validContent(a.content)) return false;
  tr.setNodeMarkup(at, b.type, b.attrs, b.marks);
  patchInline(tr, a, b, at + 1, edits);
  return true;
}

function same(a: PMNode, b: PMNode): boolean {
  return a === b || a.eq(b);
}

function replace(tr: Transaction, from: number, to: number, nodes: PMNode[], edits: Edit[]): void {
  tr.replaceWith(from, to, nodes);
  edits.push({ at: from, removed: to - from, added: nodes.reduce((n, x) => n + x.nodeSize, 0) });
}

/**
 * The inline content as one key per position: a character with its marks,
 * or a whole inline node. Every inline leaf is one position wide, so an
 * index into this list is an offset into the content.
 */
function units(node: PMNode): string[] {
  const out: string[] = [];
  node.forEach((child) => {
    if (!child.isText) {
      out.push("\u0000" + JSON.stringify(child.toJSON()));
      return;
    }
    const marks = child.marks.length > 0 ? "\u0001" + JSON.stringify(child.marks.map((m) => m.toJSON())) : "";
    for (let i = 0; i < child.text!.length; i++) out.push(child.text![i] + marks);
  });
  return out;
}

function patchInline(tr: Transaction, old: PMNode, next: PMNode, pos: number, edits: Edit[]): void {
  const changes = diffSlices(units(old), units(next));
  for (let i = changes.length - 1; i >= 0; i--) {
    const c = changes[i];
    tr.replace(pos + c.a0, pos + c.a1, next.slice(c.b0, c.b1));
    edits.push({ at: pos + c.a0, removed: c.a1 - c.a0, added: c.b1 - c.b0 });
  }
}
