import type { Root, RootContent } from "mdast";
import { fromMarkdown } from "mdast-util-from-markdown";
import { frontmatterFromMarkdown } from "mdast-util-frontmatter";
import { gfmFromMarkdown } from "mdast-util-gfm";
import { frontmatter } from "micromark-extension-frontmatter";
import { gfm } from "micromark-extension-gfm";

const extensions = [gfm(), frontmatter(["yaml"])];
const mdastExtensions = [gfmFromMarkdown(), frontmatterFromMarkdown(["yaml"])];

/** One top-level block of a parsed text. */
export interface Parsed {
  node: RootContent;
  /** The block's source, including spaces trailing its last line. */
  src: string;
  /** What follows the block up to the next one, or to the end. */
  gap: string;
  /** Offset of src in the parsed text. */
  start: number;
}

export interface ParsedText {
  /** Text before the first block. */
  head: string;
  blocks: Parsed[];
}

function parse(text: string): Root {
  return fromMarkdown(text, { extensions, mdastExtensions });
}

/**
 * Splits text into its top-level blocks. Concatenating head and every src
 * and gap gives the text back exactly.
 *
 * context is link and footnote definitions from elsewhere in the document.
 * A reference like [text][label] only parses as one when its definition is
 * in view, so a piece of a document has to be parsed with them appended.
 */
export function parseBlocks(text: string, context: string[] = []): ParsedText {
  const suffix = context.length > 0 ? "\n\n" + context.join("\n\n") + "\n" : "";
  const root = parse(text + suffix);
  const nodes = root.children.filter((n) => n.position!.start.offset! < text.length);
  const blocks: Parsed[] = [];
  nodes.forEach((node, i) => {
    const start = node.position!.start.offset!;
    const next = i + 1 < nodes.length ? nodes[i + 1].position!.start.offset! : text.length;
    const end = Math.min(node.position!.end.offset!, next, text.length);
    blocks.push({ node, start, src: text.slice(start, end), gap: text.slice(end, next) });
  });
  const head = blocks.length > 0 ? text.slice(0, blocks[0].start) : text;
  return { head, blocks };
}

/** True for blocks that define a link or footnote label. */
export function isDefinition(node: RootContent): boolean {
  return node.type === "definition" || node.type === "footnoteDefinition";
}
