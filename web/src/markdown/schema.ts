import { Schema, type MarkSpec, type NodeSpec } from "prosemirror-model";
import { tableNodes } from "prosemirror-tables";

/*
The editor's document model. It covers GFM. Anything else in a file (raw
HTML, front matter, link definitions, footnotes) is held in raw_block or
raw_inline, which keep the source text verbatim, so nothing is ever dropped
because the editor has no node for it.
*/

const SAFE_URL = /^(https?:|mailto:|#|[^:]*$|[^:]*[/?#])/i;

/** A link target the page may put in an href. */
export function safeHref(url: string): string {
  return SAFE_URL.test(url.trim()) ? url : "#";
}

/** Where an image in a document is loaded from; "" if it cannot be shown. */
export function imageURL(src: string, docPath: string): string {
  if (/^[a-z][a-z0-9+.-]*:/i.test(src) || src.startsWith("//")) return "";
  const parts = src.startsWith("/") ? [] : docPath.split("/").slice(0, -1);
  for (const part of src.split(/[?#]/)[0].split("/")) {
    if (part === "..") parts.pop();
    else if (part !== "." && part !== "") parts.push(part);
  }
  return "/files/" + parts.map(encodeURIComponent).join("/");
}

const tables = tableNodes({
  tableGroup: "block",
  cellContent: "inline*",
  cellAttributes: {
    align: {
      default: null,
      getFromDOM: (dom) => dom.style.textAlign || null,
      setDOMAttr: (value, attrs) => {
        if (value) attrs.style = `text-align: ${value}`;
      },
    },
  },
});

const nodes: Record<string, NodeSpec> = {
  doc: { content: "block+" },
  paragraph: {
    content: "inline*",
    group: "block",
    parseDOM: [{ tag: "p" }],
    toDOM: () => ["p", 0],
  },
  heading: {
    attrs: { level: { default: 1 } },
    content: "inline*",
    group: "block",
    defining: true,
    parseDOM: [1, 2, 3, 4, 5, 6].map((level) => ({ tag: `h${level}`, attrs: { level } })),
    toDOM: (node) => [`h${node.attrs.level}`, 0],
  },
  blockquote: {
    content: "block+",
    group: "block",
    defining: true,
    parseDOM: [{ tag: "blockquote" }],
    toDOM: () => ["blockquote", 0],
  },
  bullet_list: {
    content: "list_item+",
    group: "block",
    attrs: { spread: { default: false } },
    parseDOM: [{ tag: "ul" }],
    toDOM: () => ["ul", 0],
  },
  ordered_list: {
    content: "list_item+",
    group: "block",
    attrs: { start: { default: 1 }, spread: { default: false } },
    parseDOM: [
      { tag: "ol", getAttrs: (dom) => ({ start: Number((dom as HTMLElement).getAttribute("start") ?? 1) }) },
    ],
    toDOM: (node) => (node.attrs.start === 1 ? ["ol", 0] : ["ol", { start: node.attrs.start }, 0]),
  },
  list_item: {
    content: "block+",
    defining: true,
    // checked is null for a plain item, true or false for a task.
    attrs: { checked: { default: null }, spread: { default: false } },
    parseDOM: [{ tag: "li" }],
    toDOM: (node) => {
      const checked = node.attrs.checked;
      if (checked === null) return ["li", 0];
      return ["li", { class: "task", "data-checked": String(checked) }, 0];
    },
  },
  code_block: {
    content: "text*",
    marks: "",
    group: "block",
    code: true,
    defining: true,
    attrs: { info: { default: "" } },
    parseDOM: [{ tag: "pre", preserveWhitespace: "full" }],
    toDOM: (node) => ["pre", { "data-info": node.attrs.info }, ["code", 0]],
  },
  horizontal_rule: {
    group: "block",
    parseDOM: [{ tag: "hr" }],
    toDOM: () => ["hr"],
  },
  raw_block: {
    content: "text*",
    marks: "",
    group: "block",
    code: true,
    defining: true,
    attrs: { kind: { default: "html" } },
    toDOM: (node) => ["pre", { class: "raw-block", "data-kind": node.attrs.kind }, ["code", 0]],
  },
  ...tables,
  text: { group: "inline" },
  image: {
    inline: true,
    group: "inline",
    atom: true,
    attrs: { src: { default: "" }, alt: { default: "" }, title: { default: null } },
    parseDOM: [
      {
        tag: "img[data-src]",
        getAttrs: (dom) => {
          const el = dom as HTMLElement;
          return { src: el.dataset.src, alt: el.getAttribute("alt") ?? "", title: el.getAttribute("title") };
        },
      },
    ],
    // The real rendering is the node view in the editor, which knows the
    // document's path. This form is what goes on the clipboard.
    toDOM: (node) => ["img", { "data-src": node.attrs.src, alt: node.attrs.alt, title: node.attrs.title }],
  },
  hard_break: {
    inline: true,
    group: "inline",
    selectable: false,
    parseDOM: [{ tag: "br" }],
    toDOM: () => ["br"],
  },
  raw_inline: {
    inline: true,
    group: "inline",
    atom: true,
    attrs: { src: { default: "" } },
    parseDOM: [{ tag: "code.raw-inline", getAttrs: (dom) => ({ src: (dom as HTMLElement).textContent ?? "" }) }],
    toDOM: (node) => ["code", { class: "raw-inline" }, node.attrs.src],
  },
};

const marks: Record<string, MarkSpec> = {
  link: {
    attrs: { href: { default: "" }, title: { default: null } },
    inclusive: false,
    parseDOM: [
      {
        tag: "a[href]",
        getAttrs: (dom) => {
          const el = dom as HTMLElement;
          return { href: el.dataset.href ?? el.getAttribute("href") ?? "", title: el.getAttribute("title") };
        },
      },
    ],
    // data-href keeps the target as written; href only ever gets a safe one.
    toDOM: (mark) => [
      "a",
      { href: safeHref(mark.attrs.href), "data-href": mark.attrs.href, title: mark.attrs.title, rel: "noopener noreferrer" },
      0,
    ],
  },
  strong: {
    parseDOM: [{ tag: "strong" }, { tag: "b" }],
    toDOM: () => ["strong", 0],
  },
  em: {
    parseDOM: [{ tag: "em" }, { tag: "i" }],
    toDOM: () => ["em", 0],
  },
  strike: {
    parseDOM: [{ tag: "s" }, { tag: "del" }],
    toDOM: () => ["s", 0],
  },
  code: {
    excludes: "_",
    parseDOM: [{ tag: "code" }],
    toDOM: () => ["code", 0],
  },
};

export const schema = new Schema({ nodes, marks });
