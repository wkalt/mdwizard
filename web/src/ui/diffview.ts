import type { Segment } from "./api";
import { h } from "./dom";

// Unchanged text longer than this is folded down to its two ends.
const FOLD = 400;
const KEEP = 160;

function folded(text: string, first: boolean, last: boolean): (Node | string)[] {
  if (text.length <= FOLD) return [text];
  const head = first ? "" : text.slice(0, KEEP);
  const tail = last ? "" : text.slice(text.length - KEEP);
  const hidden = text.length - head.length - tail.length;
  return [head, h("span", { class: "fold" }, `⋯ ${hidden} unchanged characters ⋯`), tail];
}

/**
 * Renders a diff as running text with removals struck and additions marked.
 * Long unchanged stretches are folded, so what changed is what shows.
 */
export function renderDiff(segments: Segment[]): HTMLElement {
  const out = h("div", { class: "diff" });
  if (!segments.some((s) => s.op !== "=")) {
    out.append(h("p", { class: "muted" }, "No changes."));
    return out;
  }
  segments.forEach((s, i) => {
    if (s.op === "=") out.append(...folded(s.text, i === 0, i === segments.length - 1));
    else out.append(h(s.op === "-" ? "del" : "ins", {}, s.text));
  });
  return out;
}
