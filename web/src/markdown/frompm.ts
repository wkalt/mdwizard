import type { BlockContent, PhrasingContent, RootContent, Table, TableCell, TableRow } from "mdast";
import type { Node as PMNode } from "prosemirror-model";

/**
 * Converts an editor block back to a markdown tree for serializing.
 *
 * Trailing spaces of a paragraph or heading cannot be expressed in markdown.
 * They are taken off here and carried in data.tail, and the serializer
 * writes them after the block as plain spaces.
 */
export function fromPM(node: PMNode): RootContent {
  switch (node.type.name) {
    case "paragraph":
      return withTail({ type: "paragraph", children: [] }, node);
    case "heading":
      return withTail({ type: "heading", depth: node.attrs.level, children: [] }, node);
    case "blockquote":
      return { type: "blockquote", children: children(node) as BlockContent[] };
    case "bullet_list":
    case "ordered_list":
      return {
        type: "list",
        ordered: node.type.name === "ordered_list",
        start: node.type.name === "ordered_list" ? node.attrs.start : null,
        spread: node.attrs.spread,
        children: children(node) as never,
      };
    case "list_item":
      return { type: "listItem", checked: node.attrs.checked, spread: node.attrs.spread, children: children(node) as never };
    case "code_block":
      return code(node);
    case "horizontal_rule":
      return { type: "thematicBreak" };
    case "table":
      return table(node);
  }
  return { type: "html", value: node.textContent };
}

function children(node: PMNode): RootContent[] {
  const out: RootContent[] = [];
  node.forEach((child) => {
    // An empty paragraph has no markdown form; it exists only in the editor.
    if (child.type.name === "paragraph" && child.childCount === 0 && node.childCount > 1) return;
    out.push(fromPM(child));
  });
  return out;
}

function code(node: PMNode): RootContent {
  const info = String(node.attrs.info).trim();
  const space = info.search(/\s/);
  return {
    type: "code",
    lang: (space < 0 ? info : info.slice(0, space)) || null,
    meta: space < 0 ? null : info.slice(space + 1).trim() || null,
    value: node.textContent,
  };
}

function table(node: PMNode): Table {
  const rows: TableRow[] = [];
  const align: Table["align"] = [];
  node.forEach((row, _, r) => {
    const cells: TableCell[] = [];
    row.forEach((cell) => {
      if (r === 0) align.push(cell.attrs.align ?? null);
      cells.push({ type: "tableCell", children: phrasing(cell) });
    });
    rows.push({ type: "tableRow", children: cells });
  });
  return { type: "table", align, children: rows };
}

type TextBlock = Extract<RootContent, { type: "paragraph" | "heading" }>;

function withTail(out: TextBlock, node: PMNode): RootContent {
  const inline = phrasing(node);
  const last = inline[inline.length - 1];
  if (last?.type === "text") {
    const kept = last.value.replace(/[ \t]+$/, "");
    const tail = last.value.slice(kept.length);
    if (tail) {
      out.data = { tail } as never;
      if (kept) last.value = kept;
      else inline.pop();
    }
  }
  out.children = inline;
  return out;
}

// One inline node with the names of the marks on it.
interface Piece {
  node: PMNode;
  marks: Set<string>;
}

// Marks nest in this order, outermost first. Code is always innermost,
// because a code span cannot contain anything.
const ORDER = ["link", "strong", "em", "strike"] as const;
const WRAP: Record<string, "strong" | "emphasis" | "delete"> = { strong: "strong", em: "emphasis", strike: "delete" };

function phrasing(node: PMNode): PhrasingContent[] {
  const pieces: Piece[] = [];
  node.forEach((child) => pieces.push({ node: child, marks: new Set(child.marks.map((m) => m.type.name)) }));
  return nest(pieces, 0);
}

function linkKey(p: Piece): string | undefined {
  const link = p.node.marks.find((m) => m.type.name === "link");
  return link ? JSON.stringify([link.attrs.href, link.attrs.title]) : undefined;
}

/** Groups consecutive pieces sharing the mark at this level and wraps them. */
function nest(pieces: Piece[], level: number): PhrasingContent[] {
  if (level === ORDER.length) return pieces.flatMap(leaf);
  const name = ORDER[level];
  const key = (p: Piece) => (name === "link" ? linkKey(p) : p.marks.has(name) ? name : undefined);
  const out: PhrasingContent[] = [];
  for (let i = 0; i < pieces.length; ) {
    const k = key(pieces[i]);
    let j = i + 1;
    while (j < pieces.length && key(pieces[j]) === k) j++;
    const run = pieces.slice(i, j);
    out.push(...(k === undefined ? nest(run, level + 1) : wrap(name, run, level)));
    i = j;
  }
  return out;
}

function wrap(name: string, run: Piece[], level: number): PhrasingContent[] {
  if (name === "link") {
    const link = run[0].node.marks.find((m) => m.type.name === "link")!;
    return [{ type: "link", url: link.attrs.href, title: link.attrs.title, children: nest(run, level + 1) as never }];
  }
  // Emphasis cannot begin or end with a space, so spaces at the edges of
  // the run are moved outside it.
  const first = run[0].node;
  const last = run[run.length - 1].node;
  const lead = first.isText && !run[0].marks.has("code") ? /^\s*/.exec(first.text!)![0] : "";
  const trail = last.isText && !run[run.length - 1].marks.has("code") ? /\s*$/.exec(last.text!)![0] : "";
  const inner = trimRun(run, lead.length, trail.length);
  const out: PhrasingContent[] = [];
  if (lead) out.push({ type: "text", value: lead });
  if (inner.length > 0) out.push({ type: WRAP[name], children: nest(inner, level + 1) as never });
  if (trail && (inner.length > 0 || !lead)) out.push({ type: "text", value: trail });
  return out;
}

function trimRun(run: Piece[], lead: number, trail: number): Piece[] {
  const out = run.map((p) => ({ ...p }));
  if (lead) out[0].node = out[0].node.cut(lead);
  const last = out[out.length - 1];
  if (trail && last.node.nodeSize > trail) last.node = last.node.cut(0, last.node.nodeSize - trail);
  else if (trail) out.pop();
  return out.filter((p) => !p.node.isText || p.node.text !== "");
}

function leaf(p: Piece): PhrasingContent[] {
  const n = p.node;
  switch (n.type.name) {
    case "text":
      if (p.marks.has("code")) return [{ type: "inlineCode", value: n.text! }];
      return [{ type: "text", value: n.text! }];
    case "hard_break":
      return [{ type: "break" }];
    case "image":
      return [{ type: "image", url: n.attrs.src, alt: n.attrs.alt, title: n.attrs.title }];
  }
  return [{ type: "html", value: n.attrs.src }];
}
