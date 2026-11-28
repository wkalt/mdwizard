import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { test } from "node:test";
import type { Node as PMNode } from "prosemirror-model";
import { EditorState, type Transaction } from "prosemirror-state";
import { applyEdits, type TextEdit } from "../src/diff/text";
import { schema } from "../src/markdown/schema";
import { DocModel } from "../src/model/model";

const corpus = readdirSync("../testdata/corpus").map((name) => ({
  name,
  text: readFileSync(`../testdata/corpus/${name}`, "utf8"),
}));

/** The editor position of the first occurrence of text in the document. */
function find(doc: PMNode, needle: string): number {
  let found = -1;
  doc.descendants((node, pos) => {
    if (found < 0 && node.isText && node.text!.includes(needle)) found = pos + node.text!.indexOf(needle);
    return found < 0;
  });
  assert.ok(found >= 0, `${JSON.stringify(needle)} not in document`);
  return found;
}

/** Applies an editor change to the model and returns the new source. */
function edit(model: DocModel, change: (tr: Transaction) => void): { edits: TextEdit[]; source: string } {
  const before = model.source;
  const tr = EditorState.create({ doc: model.doc }).tr;
  change(tr);
  const edits = model.update(tr.doc);
  const source = applyEdits(before, edits);
  assert.equal(model.source, source, "the model's source and the edits it reports agree");
  return { edits, source };
}

const typeAt = (model: DocModel, needle: string, text: string) =>
  edit(model, (tr) => tr.insertText(text, find(model.doc, needle)));

test("opening a document changes nothing", () => {
  for (const { name, text } of corpus) {
    const model = new DocModel(text);
    assert.equal(model.source, text, name);
    assert.deepEqual(model.update(model.doc), [], name);
    const state = EditorState.create({ doc: model.doc });
    assert.deepEqual(model.update(state.tr.setSelection(state.selection).doc), [], name);
  }
});

test("an edit inside one block changes no byte outside it", () => {
  for (const { name, text } of corpus) {
    const count = new DocModel(text).blocks.length;
    for (let i = 0; i < count; i++) {
      const model = new DocModel(text);
      const block = model.blocks[i];
      if (block.src === "" || block.node.textContent === "") continue;
      let start = model.head.length;
      for (let k = 0; k < i; k++) start += model.blocks[k].src.length + model.blocks[k].gap.length;
      const end = start + block.src.length;
      let pos = 0;
      for (let k = 0; k < i; k++) pos += model.blocks[k].node.nodeSize;
      let inner = -1;
      block.node.descendants((n, p) => {
        if (inner < 0 && n.isText) inner = p;
        return inner < 0;
      });
      const { source } = edit(model, (tr) => tr.insertText("EDIT", pos + 1 + inner));
      const where = `${name} block ${i}`;
      assert.equal(source.slice(0, start), text.slice(0, start), `${where}: before`);
      assert.equal(source.slice(source.length - (text.length - end)), text.slice(end), `${where}: after`);
      assert.ok(source.includes("EDIT"), where);
      // Raw source can become something else when edited; that is the
      // user's doing, and verify() catches the editor up.
      if (block.node.type.name === "raw_block") continue;
      assert.ok(new DocModel(source).doc.eq(model.doc), `${where}: the new source reads back as the edited document`);
    }
  }
});

test("typing produces the smallest edit", () => {
  const table: [string, string, string, string, TextEdit[]][] = [
    ["a letter inside a word", "The quick brown fox.\n", "ick", "X", [{ pos: 6, del: 0, ins: "X" }]],
    ["a word", "one two\n", "two", "and ", [{ pos: 4, del: 0, ins: "and " }]],
    ["inside emphasis", "an *important* point\n", "portant", "X", [{ pos: 6, del: 0, ins: "X" }]],
    ["in a list item", "- one\n- two\n", "two", "X", [{ pos: 8, del: 0, ins: "X" }]],
    ["in a table cell", "| a | b |\n|---|---|\n| c | d |\n", "d", "X", [{ pos: 26, del: 0, ins: "X" }]],
    ["an astral character is not split", "a 😀 b\n", " b", "😁", [{ pos: 4, del: 0, ins: "😁" }]],
    ["text needing an escape", "plain\n", "plain", "*", [{ pos: 0, del: 0, ins: "\\*" }]],
  ];
  for (const [name, src, needle, text, want] of table) {
    const model = new DocModel(src);
    assert.deepEqual(typeAt(model, needle, text).edits, want, name);
  }
});

test("an edit keeps the formatting of the rest of its block", () => {
  const table: [string, string, string, string][] = [
    ["star bullets", "* one\n* two\n* three\n", "two", "* one\n* Xtwo\n* three\n"],
    ["underscore emphasis", "some _emphasis_ and more\n", "more", "some _emphasis_ and Xmore\n"],
    ["ordered list numbered with ones", "1. a\n1. b\n1. c\n", "b", "1. a\n1. Xb\n1. c\n"],
    ["setext heading", "Title\n=====\n", "Title", "XTitle\n=====\n"],
    ["unpadded table", "|a|b|\n|-|-|\n|c|d|\n", "d", "|a|b|\n|-|-|\n|c|Xd|\n"],
    ["indented nested list", "-   one\n    -   two\n", "two", "-   one\n    -   Xtwo\n"],
    ["soft break in a paragraph", "line one\nline two\n", "two", "line one\nline Xtwo\n"],
    ["tilde fence", "~~~\ncode\n~~~\n", "code", "~~~\nXcode\n~~~\n"],
    ["reference link in the paragraph", "see [the docs][d] here\n\n[d]: http://x\n", "here", "see [the docs][d] Xhere\n\n[d]: http://x\n"],
  ];
  for (const [name, src, needle, want] of table) {
    const model = new DocModel(src);
    assert.equal(typeAt(model, needle, "X").source, want, name);
  }
});

test("structural edits", () => {
  const para = (text: string) => schema.nodes.paragraph.create(null, text ? schema.text(text) : null);
  const table: [string, string, (m: DocModel, tr: Transaction) => void, string][] = [
    ["split a paragraph", "one two\n\nend\n", (m, tr) => tr.split(find(m.doc, "two")), "one \n\ntwo\n\nend\n"],
    ["join two paragraphs", "one\n\ntwo\n\nend\n", (m, tr) => tr.join(find(m.doc, "two") - 1), "onetwo\n\nend\n"],
    ["append a paragraph", "one\n", (m, tr) => tr.insert(m.doc.content.size, para("two")), "one\n\ntwo\n"],
    ["append to a file with no final newline", "one", (m, tr) => tr.insert(m.doc.content.size, para("two")), "one\n\ntwo"],
    ["insert between tight blocks", "# T\ntext\n", (m, tr) => tr.insert(find(m.doc, "text") - 1, para("new")), "# T\n\nnew\n\ntext\n"],
    ["tight blocks stay tight when one is edited", "# T\ntext\n", (m, tr) => tr.insertText("X", find(m.doc, "text")), "# T\nXtext\n"],
    ["delete the last block", "one\n\ntwo\n", (m, tr) => tr.delete(find(m.doc, "two") - 1, m.doc.content.size), "one\n"],
    ["delete the first block", "one\n\ntwo\n", (m, tr) => tr.delete(0, find(m.doc, "two") - 1), "two\n"],
    ["delete a middle block", "one\n\ntwo\n\nthree\n", (m, tr) => tr.delete(find(m.doc, "two") - 1, find(m.doc, "three") - 1), "one\n\nthree\n"],
    ["an empty paragraph adds nothing", "one\n", (m, tr) => tr.insert(m.doc.content.size, para("")), "one\n"],
    ["delete everything", "one\n\ntwo\n", (m, tr) => tr.delete(0, m.doc.content.size), ""],
    ["turn a paragraph into a heading", "one\n\ntwo\n", (_m, tr) => tr.setBlockType(1, 1, schema.nodes.heading, { level: 2 }), "## one\n\ntwo\n"],
  ];
  for (const [name, src, change, want] of table) {
    const model = new DocModel(src);
    const { source } = edit(model, (tr) => change(model, tr));
    assert.equal(source, want, name);
  }
});

test("an empty paragraph becomes real when typed in, wherever it is", () => {
  const empty = schema.nodes.paragraph.create();
  const table: [string, string, number, string][] = [
    ["at the end", "one\n", 1, "one\n\nnew\n"],
    ["at the start", "one\n", 0, "new\n\none\n"],
    ["in the middle", "one\n\ntwo\n", 1, "one\n\nnew\n\ntwo\n"],
    ["at the end with no final newline", "one", 1, "one\n\nnew"],
  ];
  for (const [name, src, index, want] of table) {
    const model = new DocModel(src);
    let pos = 0;
    for (let i = 0; i < index; i++) pos += model.doc.child(i).nodeSize;
    assert.equal(edit(model, (tr) => tr.insert(pos, empty)).source, src, `${name}: empty adds nothing`);
    assert.equal(edit(model, (tr) => tr.insertText("new", pos + 1)).source, want, name);
    assert.ok(new DocModel(want).doc.eq(model.doc), name);
  }
  const model = new DocModel("only\n");
  edit(model, (tr) => tr.delete(0, model.doc.content.size));
  assert.equal(edit(model, (tr) => tr.insertText("again", 1)).source, "again\n", "typing into an emptied document");
});

test("remote changes rebuild only what changed", () => {
  const src = "# Title\n\nFirst paragraph.\n\n- item one\n- item two\n\nLast paragraph.\n";
  const table: [string, string, number[]][] = [
    ["edit inside a paragraph", src.replace("First", "Opening"), [1]],
    ["edit inside the list", src.replace("item two", "item 2"), [2]],
    ["append to the end", src + "\nAppended.\n", [4]],
    ["insert a block in the middle", src.replace("- item one", "New para.\n\n- item one"), [2]],
    ["delete a block", src.replace("First paragraph.\n\n", ""), []],
    ["change the first line", src.replace("# Title", "## Title"), [0]],
  ];
  for (const [name, next, changed] of table) {
    const model = new DocModel(src);
    const before = model.blocks.map((b) => b.node);
    const doc = model.remote(next)!;
    assert.equal(model.source, next, name);
    assert.ok(doc.eq(new DocModel(next).doc), `${name}: same as a full parse`);
    const fresh: number[] = [];
    doc.forEach((node, _, i) => {
      if (!before.includes(node)) fresh.push(i);
    });
    assert.deepEqual(fresh, changed, `${name}: which nodes are new`);
  }
  const same = new DocModel(src);
  assert.equal(same.remote(src), null);
});

test("remote changes that reach past the block they are in", () => {
  const table: [string, string, string][] = [
    ["opening a code fence swallows what follows", "one\n\ntwo\n\nthree\n", "one\n\n```\ntwo\n\nthree\n"],
    ["closing it again", "one\n\n```\ntwo\n\nthree\n", "one\n\ntwo\n\nthree\n"],
    ["removing a blank line joins paragraphs", "one\n\ntwo\n\nthree\n", "one\ntwo\n\nthree\n"],
    ["an underline turns a paragraph into a heading", "one\n\ntwo\n", "one\n===\n\ntwo\n"],
    ["a definition appears and makes a reference a link", "see [x][r]\n\nend\n", "see [x][r]\n\nend\n\n[r]: http://x\n"],
    ["a definition goes away", "see [x][r]\n\n[r]: http://x\n", "see [x][r]\n"],
    ["everything replaced", "one\n\ntwo\n", "# New\n\n- a\n- b\n"],
    ["everything deleted", "one\n\ntwo\n", ""],
    ["text added before the first block", "one\n", "zero\n\none\n"],
    ["leading blank lines", "one\n", "\n\none\n"],
  ];
  for (const [name, before, after] of table) {
    const model = new DocModel(before);
    const doc = model.remote(after)!;
    assert.equal(model.source, after, name);
    assert.ok(doc.eq(new DocModel(after).doc), name);
    assert.ok(doc.childCount >= 1, name);
  }
});

test("a remote change leaves an empty paragraph the user is in", () => {
  const model = new DocModel("one\n\ntwo\n");
  const at = model.doc.child(0).nodeSize;
  edit(model, (tr) => tr.insert(at, schema.nodes.paragraph.create()));
  const table: [string, string][] = [
    ["change before it", "ONE\n\ntwo\n"],
    ["change after it", "ONE\n\nTWO\n"],
  ];
  for (const [name, next] of table) {
    const doc = model.remote(next)!;
    assert.equal(doc.childCount, 3, name);
    assert.equal(doc.child(1).childCount, 0, name);
    assert.equal(model.source, next, name);
    model.adopt(doc);
  }
  assert.equal(edit(model, (tr) => tr.insertText("mid", at + 1)).source, "ONE\n\nmid\n\nTWO\n");
});

test("local and remote edits interleave", () => {
  const model = new DocModel("alpha beta\n\ngamma delta\n");
  typeAt(model, "beta", "X");
  model.adopt(model.remote(model.source.replace("gamma", "GAMMA"))!);
  typeAt(model, "delta", "Y");
  model.adopt(model.remote(model.source.replace("alpha", "ALPHA"))!);
  assert.equal(model.source, "ALPHA Xbeta\n\nGAMMA Ydelta\n");
  assert.ok(model.doc.eq(new DocModel(model.source).doc));
});

test("positions map between the editor and the source", () => {
  const src = "# Title\n\nSome *emphasis* and `code` here.\n\n- item one\n- item **two**\n\n| a | b |\n|---|---|\n| c | dd |\n";
  const model = new DocModel(src);
  for (const word of ["Title", "emphasis", "code", "here", "one", "two", "dd"]) {
    const from = find(model.doc, word);
    const lo = model.toSource(from, 1);
    const hi = model.toSource(from + word.length, -1);
    assert.equal(src.slice(lo, hi), word, `to source: ${word}`);
    assert.deepEqual(model.toEditor(lo, hi), [[from, from + word.length]], `to editor: ${word}`);
  }
  const from = find(model.doc, "emphasis");
  const to = find(model.doc, "code") + 4;
  const lo = model.toSource(from, 1);
  const hi = model.toSource(to, -1);
  assert.equal(src.slice(lo, hi), "emphasis* and `code");
  assert.deepEqual(model.toEditor(lo, hi), [
    [from, from + 8],
    [from + 8, from + 13],
    [from + 13, to],
  ]);
  const across = model.toEditor(src.indexOf("Title"), src.indexOf("one") + 3);
  assert.equal(across.length, 7, "a range across blocks covers the text in each");
});

test("positions still map after a local edit", () => {
  const model = new DocModel("one two three\n");
  typeAt(model, "two", "and ");
  const from = find(model.doc, "three");
  const lo = model.toSource(from, 1);
  assert.equal(model.source.slice(lo, lo + 5), "three");
});

test("verify corrects an editor state the source does not describe", () => {
  // Two lists in a row are one list in markdown.
  const model = new DocModel("- a\n\ntext\n\n- b\n\nend\n");
  edit(model, (tr) => tr.delete(find(model.doc, "text") - 1, find(model.doc, "text") + 5));
  assert.equal(model.doc.childCount, 3, "the editor has two lists and a paragraph");
  const fixed = model.verify(-1);
  assert.ok(fixed, "verify notices");
  assert.ok(fixed.eq(new DocModel(model.source).doc));
  assert.equal(fixed.child(0).childCount, 2, "one list of two items");
  assert.equal(model.verify(-1), null, "nothing left to fix");

  const typing = new DocModel("- a\n\ntext\n\n- b\n");
  edit(typing, (tr) => tr.delete(find(typing.doc, "text") - 1, find(typing.doc, "text") + 5));
  assert.equal(typing.verify(0), null, "the block being typed in is left alone");
  assert.ok(typing.verify(-1), "and corrected once the cursor has left");
});
