import type { Segment } from "./api";
import { h } from "./dom";

// How much unchanged text is kept on each side of a change. More is folded.
const CONTEXT = { full: 160, compact: 48 };

function folded(text: string, keep: number, first: boolean, last: boolean): (Node | string)[] {
  if (text.length <= 2 * keep + 40) return [text];
  const head = first ? "" : text.slice(0, keep);
  const tail = last ? "" : text.slice(text.length - keep);
  return [head, h("span", { class: "fold" }, "⋯"), tail];
}

/**
 * Renders a diff as running text with removals struck and additions marked.
 * Long unchanged stretches are folded, so what changed is what shows. The
 * compact form keeps less around each change, for a narrow column.
 */
export function renderDiff(segments: Segment[], size: keyof typeof CONTEXT = "full"): HTMLElement {
  const out = h("div", { class: "diff" });
  if (!segments.some((s) => s.op !== "=")) {
    out.append(h("p", { class: "muted" }, "No changes."));
    return out;
  }
  segments.forEach((s, i) => {
    if (s.op === "=") out.append(...folded(s.text, CONTEXT[size], i === 0, i === segments.length - 1));
    else out.append(h(s.op === "-" ? "del" : "ins", {}, s.text));
  });
  return out;
}
