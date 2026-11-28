import { common, createLowlight } from "lowlight";
import type { Node as PMNode } from "prosemirror-model";
import { Plugin } from "prosemirror-state";
import { Decoration, DecorationSet } from "prosemirror-view";

const lowlight = createLowlight(common);

// A highlighted piece of a code block: offsets into its text, and a class.
type Piece = [number, number, string];

interface Hast {
  type: string;
  value?: string;
  properties?: { className?: string[] };
  children?: Hast[];
}

function flatten(node: Hast, classes: string, at: { n: number }, out: Piece[]): void {
  if (node.type === "text") {
    const len = node.value!.length;
    if (classes) out.push([at.n, at.n + len, classes]);
    at.n += len;
    return;
  }
  const own = node.properties?.className?.join(" ") ?? "";
  for (const child of node.children ?? []) flatten(child, own ? (classes ? `${classes} ${own}` : own) : classes, at, out);
}

// Highlighting is cached per node. An unchanged code block is the same
// object from one state to the next, so it is highlighted once.
const cache = new WeakMap<PMNode, Piece[]>();

function pieces(node: PMNode): Piece[] {
  const hit = cache.get(node);
  if (hit) return hit;
  const out: Piece[] = [];
  const lang = String(node.attrs.info).split(/\s/)[0].toLowerCase();
  if (lang && lowlight.registered(lang)) {
    flatten(lowlight.highlight(lang, node.textContent) as Hast, "", { n: 0 }, out);
  }
  cache.set(node, out);
  return out;
}

function decorate(doc: PMNode): DecorationSet {
  const out: Decoration[] = [];
  doc.descendants((node, pos) => {
    if (node.type.name !== "code_block") return !node.isTextblock;
    for (const [from, to, cls] of pieces(node)) out.push(Decoration.inline(pos + 1 + from, pos + 1 + to, { class: cls }));
    return false;
  });
  return DecorationSet.create(doc, out);
}

/** Syntax highlighting for fenced code blocks that name a language. */
export function highlight(): Plugin<DecorationSet> {
  return new Plugin<DecorationSet>({
    state: {
      init: (_, state) => decorate(state.doc),
      apply: (tr, old) => (tr.docChanged ? decorate(tr.doc) : old),
    },
    props: {
      decorations(state) {
        return this.getState(state);
      },
    },
  });
}
