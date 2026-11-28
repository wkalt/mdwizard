import type { Heading, Paragraph } from "mdast";
import { gfmToMarkdown } from "mdast-util-gfm";
import { defaultHandlers, toMarkdown, type Handle } from "mdast-util-to-markdown";
import type { Node as PMNode } from "prosemirror-model";
import { fromPM } from "./frompm";

// Writes a paragraph or heading, then the trailing spaces fromPM set aside.
function tailed(base: Handle): Handle {
  return (node: Paragraph | Heading, parent, state, info) => {
    const tail = (node.data as { tail?: string } | undefined)?.tail ?? "";
    return base(node, parent, state, info) + tail;
  };
}

// Table columns are not padded to line up. Padding makes typing in one cell
// rewrite every row of the table, which is a lot of churn for the agent and
// for anything anchored there.
const gfmExtension = gfmToMarkdown({ tablePipeAlign: false });

// GFM writes a task item's checkbox from its own paragraph handler, so the
// override here has to wrap that one and not the default.
const gfmParagraph = (gfmExtension.extensions ?? [])
  .map((e) => e.handlers?.paragraph as Handle | undefined)
  .find((h) => h !== undefined);

const options = {
  bullet: "-" as const,
  emphasis: "*" as const,
  strong: "*" as const,
  rule: "-" as const,
  fences: true,
  listItemIndent: "one" as const,
  extensions: [gfmExtension],
  handlers: {
    paragraph: tailed(gfmParagraph ?? (defaultHandlers.paragraph as Handle)),
    heading: tailed(defaultHandlers.heading as Handle),
  },
};

const cache = new WeakMap<PMNode, string>();

/**
 * The markdown for one top-level editor block, in the one fixed style the
 * editor writes. Raw blocks are their own source. An empty paragraph is the
 * empty string: it has no markdown form.
 */
export function serialize(node: PMNode): string {
  const hit = cache.get(node);
  if (hit !== undefined) return hit;
  let out: string;
  if (node.type.name === "raw_block") out = node.textContent;
  else if (node.type.name === "paragraph" && node.childCount === 0) out = "";
  else out = toMarkdown({ type: "root", children: [fromPM(node)] }, options).replace(/\n+$/, "");
  cache.set(node, out);
  return out;
}
