import type { Node as PMNode } from "prosemirror-model";
import type { Transaction } from "prosemirror-state";

/**
 * Turns the transaction's document into next by replacing only the stretch
 * where the two differ. Everything outside that stretch is untouched, so the
 * cursor and selection map through it, and the user's place in the text
 * survives a change that arrives from elsewhere.
 *
 * Returns the replaced range in the new document, or null if the documents
 * are already equal.
 */
export function replaceDoc(tr: Transaction, next: PMNode): { from: number; to: number } | null {
  const old = tr.doc;
  const start = old.content.findDiffStart(next.content);
  if (start === null) return null;
  let { a: endOld, b: endNew } = old.content.findDiffEnd(next.content)!;
  // The two scans can run past each other when text repeats ("aa" to "aaa").
  const overlap = start - Math.min(endOld, endNew);
  if (overlap > 0) {
    endOld += overlap;
    endNew += overlap;
  }
  tr.replace(start, endOld, next.slice(start, endNew));
  if (!tr.doc.eq(next)) tr.replaceWith(0, tr.doc.content.size, next.content);
  return { from: start, to: endNew };
}
