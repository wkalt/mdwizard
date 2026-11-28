import type { PhrasingContent, RootContent, Table } from "mdast";
import { Fragment, type Mark, type Node as PMNode } from "prosemirror-model";
import { schema } from "./schema";
import { alignLines, alignText, type Span } from "./spans";

const { nodes, marks } = schema;

/** A block converted for the editor, with its position map. */
export interface Converted {
  node: PMNode;
  spans: Span[];
}

/**
 * Converts one top-level markdown block. src is the block's source and base
 * the offset of src in the text the block's positions refer to.
 */
export function toPM(block: RootContent, src: string, base: number): Converted {
  const c = new Converter(src, base);
  return { node: c.block(block, 0), spans: c.spans };
}

class Converter {
  spans: Span[] = [];

  constructor(
    private src: string,
    private base: number,
  ) {}

  private slice(node: { position?: RootContent["position"] }): [string, number] {
    const start = node.position!.start.offset! - this.base;
    const end = Math.min(node.position!.end.offset! - this.base, this.src.length);
    return [this.src.slice(start, end), start];
  }

  /** Converts a block that will sit at position pos within the top-level block. */
  block(node: RootContent, pos: number): PMNode {
    switch (node.type) {
      case "paragraph":
        return nodes.paragraph.create(null, this.textblock(node, pos));
      case "heading":
        return nodes.heading.create({ level: node.depth }, this.textblock(node, pos));
      case "blockquote":
        return nodes.blockquote.create(null, this.blocks(node.children, pos));
      case "list": {
        const type = node.ordered ? nodes.ordered_list : nodes.bullet_list;
        return type.create({ start: node.start ?? 1, spread: !!node.spread }, this.blocks(node.children, pos));
      }
      case "listItem":
        return nodes.list_item.create(
          { checked: node.checked ?? null, spread: !!node.spread },
          this.blocks(node.children, pos),
        );
      case "code":
        return this.code(node.value, [node.lang, node.meta].filter(Boolean).join(" "), node, pos);
      case "thematicBreak":
        return nodes.horizontal_rule.create();
      case "table":
        return this.table(node, pos);
      default:
        return this.raw(node, pos);
    }
  }

  private blocks(children: RootContent[], pos: number): Fragment {
    const out: PMNode[] = [];
    let at = pos + 1;
    for (const child of children) {
      const n = this.block(child, at);
      out.push(n);
      at += n.nodeSize;
    }
    // A container must hold something; an empty list item is "- ".
    return Fragment.from(out.length > 0 ? out : [nodes.paragraph.create()]);
  }

  /**
   * The inline content of a paragraph or heading. Spaces after the last
   * child are kept as text: markdown ignores them, but the user has just
   * typed them and is about to type the next word.
   */
  private textblock(node: { children: PhrasingContent[]; position?: RootContent["position"] }, pos: number): Fragment {
    const out = this.inline(node.children, [], pos + 1);
    const last = node.children[node.children.length - 1];
    if (!last) return Fragment.from(out.nodes);
    const from = last.position!.end.offset! - this.base;
    const to = node.position!.end.offset! - this.base;
    const tail = this.src.slice(from, to);
    if (tail !== "" && /^[ \t]+$/.test(tail)) {
      out.nodes.push(schema.text(tail));
      this.spans.push({ pm: pos + 1 + out.size, pmLen: tail.length, src: from, srcLen: tail.length });
    }
    return Fragment.from(out.nodes);
  }

  private inline(children: PhrasingContent[], active: readonly Mark[], pos: number): { nodes: PMNode[]; size: number } {
    const out: PMNode[] = [];
    let size = 0;
    const push = (n: PMNode) => {
      out.push(n);
      size += n.nodeSize;
    };
    for (const child of children) {
      const mark = this.markFor(child);
      if (mark && "children" in child) {
        const inner = this.inline(child.children as PhrasingContent[], mark.addToSet(active), pos + size);
        out.push(...inner.nodes);
        size += inner.size;
        continue;
      }
      const leaf = this.leaf(child, active, pos + size);
      if (leaf) push(leaf);
    }
    return { nodes: out, size };
  }

  private markFor(node: PhrasingContent): Mark | undefined {
    switch (node.type) {
      case "emphasis":
        return marks.em.create();
      case "strong":
        return marks.strong.create();
      case "delete":
        return marks.strike.create();
      case "link":
        return marks.link.create({ href: node.url, title: node.title ?? null });
    }
    return undefined;
  }

  private leaf(node: PhrasingContent, active: readonly Mark[], pos: number): PMNode | undefined {
    const [source, start] = this.slice(node);
    switch (node.type) {
      case "text": {
        if (node.value === "") return undefined;
        alignText(source, node.value, pos, start, this.spans);
        return schema.text(node.value.replace(/\n/g, " "), active);
      }
      case "inlineCode": {
        if (node.value === "") break;
        const at = source.indexOf(node.value);
        if (at >= 0) this.spans.push({ pm: pos, pmLen: node.value.length, src: start + at, srcLen: node.value.length });
        return schema.text(node.value, marks.code.create().addToSet(active));
      }
      case "break":
        return nodes.hard_break.create();
      case "image":
        this.spans.push({ pm: pos, pmLen: 1, src: start, srcLen: source.length });
        return nodes.image.create({ src: node.url, alt: node.alt ?? "", title: node.title ?? null });
    }
    this.spans.push({ pm: pos, pmLen: 1, src: start, srcLen: source.length });
    return nodes.raw_inline.create({ src: source }, null, active);
  }

  private code(value: string, info: string, node: RootContent, pos: number): PMNode {
    const [source, start] = this.slice(node);
    // Skip the opening fence line, so a line of code equal to it is not
    // matched against the fence.
    const body = /^\s*(```|~~~)/.test(source) ? source.indexOf("\n") + 1 : 0;
    alignLines(source.slice(body), value, pos + 1, start + body, this.spans);
    return nodes.code_block.create({ info }, value ? schema.text(value) : null);
  }

  private table(node: Table, pos: number): PMNode {
    const rows: PMNode[] = [];
    let rowPos = pos + 1;
    node.children.forEach((row, r) => {
      const cells: PMNode[] = [];
      let cellPos = rowPos + 1;
      row.children.forEach((cell, c) => {
        const type = r === 0 ? nodes.table_header : nodes.table_cell;
        const inner = this.inline(cell.children, [], cellPos + 1);
        const made = type.create({ align: node.align?.[c] ?? null }, Fragment.from(inner.nodes));
        cells.push(made);
        cellPos += made.nodeSize;
      });
      const made = nodes.table_row.create(null, cells);
      rows.push(made);
      rowPos += made.nodeSize;
    });
    return nodes.table.create(null, rows);
  }

  /** Anything the editor has no node for is kept as its source. */
  private raw(node: RootContent, pos: number): PMNode {
    const [source, start] = this.slice(node);
    this.spans.push({ pm: pos + 1, pmLen: source.length, src: start, srcLen: source.length });
    return nodes.raw_block.create({ kind: node.type }, source ? schema.text(source) : null);
  }
}
