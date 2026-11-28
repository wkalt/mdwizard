import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import { parseBlocks } from "../src/markdown/parse";
import { serialize } from "../src/markdown/serialize";
import { toPM } from "../src/markdown/topm";

/** Unwraps soft breaks the way the server does for the simple cases here. */
function convert(src: string) {
  const { blocks } = parseBlocks(src);
  return blocks.map((b) => toPM(b.node, b.src, b.start));
}

test("parseBlocks reproduces the text exactly", () => {
  const dir = "../testdata/corpus";
  for (const name of readdirSync(dir)) {
    const text = readFileSync(`${dir}/${name}`, "utf8");
    const { head, blocks } = parseBlocks(text);
    assert.equal(head + blocks.map((b) => b.src + b.gap).join(""), text, name);
  }
});

// Every construct the editor writes must read back as the same thing.
const stable: [string, string][] = [
  ["paragraph", "Plain text."],
  ["marks", "Some *emphasis*, **strong**, ~~struck~~ and `code`."],
  ["nested marks", "***both*** and **bold with *italic* inside**"],
  ["link", '[text](https://example.com "Title")'],
  ["link with marks", "[**bold** link](https://example.com)"],
  ["image", '![alt text](pic.png "Title")'],
  ["hard break", "one\\\ntwo"],
  ["heading", "## A heading with *emphasis*"],
  ["blockquote", "> quoted\n>\n> second paragraph"],
  ["bullet list", "- one\n- two\n- three"],
  ["ordered list", "1. one\n2. two"],
  ["ordered list from 5", "5. five\n6. six"],
  ["task list", "- [ ] todo\n- [x] done"],
  ["nested list", "- one\n  - nested\n  - again\n- two"],
  ["loose list", "- one\n\n- two"],
  ["list item with two paragraphs", "- first\n\n  second"],
  ["code block", "```go\nfunc main() {}\n```"],
  ["code block with meta", '```js title="x"\nlet a;\n```'],
  ["empty code block", "```\n```"],
  ["rule", "---"],
  ["table", "| a | b |\n| - | - |\n| 1 | 2 |"],
  ["aligned table", "| a | b | c |\n| :- | -: | :-: |\n| 1 | 2 | 3 |"],
  ["table with marks", "| **a** | `b` |\n| - | - |\n| [x](y) | ~~z~~ |"],
  ["text that looks like syntax", "1986\\. A year, \\*not emphasis\\*, \\# not a heading"],
  ["trailing space is kept", "word "],
  ["heading trailing space is kept", "# Title "],
  ["html block", "<div>\nraw\n</div>"],
  ["inline html", "a <b>bold</b> word"],
  ["front matter", "---\ntitle: x\n---"],
  ["footnote reference", "text[^1]"],
];

for (const [name, src] of stable) {
  test(`stable: ${name}`, () => {
    const first = convert(src);
    assert.equal(first.length, 1, "one block");
    const out = serialize(first[0].node);
    const second = convert(out);
    assert.equal(second.length, 1, `one block after serializing: ${JSON.stringify(out)}`);
    assert.ok(second[0].node.eq(first[0].node), `reads back the same: ${JSON.stringify(out)}`);
    assert.equal(serialize(second[0].node), out, "serializing is a fixed point");
  });
}

test("the editor's style is already canonical for plain constructs", () => {
  const canonical = ["Plain text.", "## Heading", "- one\n- two", "1. one\n2. two", "> quote", "```go\ncode\n```", "---", "- [ ] todo"];
  for (const src of canonical) assert.equal(serialize(convert(src)[0].node), src);
});

test("node types", () => {
  const table: [string, string][] = [
    ["text", "paragraph"],
    ["# h", "heading"],
    ["> q", "blockquote"],
    ["- a", "bullet_list"],
    ["1. a", "ordered_list"],
    ["```\nc\n```", "code_block"],
    ["    indented", "code_block"],
    ["***", "horizontal_rule"],
    ["| a |\n|---|", "table"],
    ["<div>x</div>", "raw_block"],
    ["[a]: http://x", "raw_block"],
    ["[^1]: note", "raw_block"],
    ["---\na: b\n---", "raw_block"],
  ];
  for (const [src, type] of table) assert.equal(convert(src)[0].node.type.name, type, src);
});

test("raw content keeps its source verbatim", () => {
  const table: [string, string][] = [
    ["html block", "<div class='x'>\n  <b>hi</b>\n</div>"],
    ["link definition", '[ref]: https://example.com  "Title"'],
    ["footnote definition", "[^1]: A note\n    continued."],
    ["front matter", "---\ntitle:   spaced\nlist: [a, b]\n---"],
  ];
  for (const [name, src] of table) assert.equal(serialize(convert(src)[0].node), src, name);
  const inline = convert("a <span x='1'>b</span> [c][ref] d[^n]\n\n[ref]: http://x\n\n[^n]: note")[0];
  assert.equal(serialize(inline.node), "a <span x='1'>b</span> [c][ref] d[^n]");
});

test("an empty paragraph has no source", () => {
  const { node } = convert("- ")[0];
  assert.equal(node.firstChild!.firstChild!.type.name, "paragraph");
  assert.equal(serialize(node), "-");
});

test("spans map text positions to source offsets", () => {
  const src = "Some *emphasis* and `code` and \\*escaped\\* &amp; ![img](a.png) end";
  const { node, spans } = convert(src)[0];
  const text = node.textContent;
  for (const word of ["Some", "emphasis", "code", "escaped", "end"]) {
    const pm = text.indexOf(word) + 1 + (word === "end" ? 1 : 0); // +1 for the paragraph's opening, +1 after the image
    const span = spans.find((s) => pm >= s.pm && pm < s.pm + s.pmLen)!;
    assert.ok(span, word);
    const at = span.src + (pm - span.pm);
    assert.equal(src.slice(at, at + word.length), word, word);
  }
  const image = spans.find((s) => s.pmLen === 1 && s.srcLen > 1)!;
  assert.equal(src.slice(image.src, image.src + image.srcLen), "![img](a.png)");
});
