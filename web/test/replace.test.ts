import assert from "node:assert/strict";
import { test } from "node:test";
import { EditorState, TextSelection } from "prosemirror-state";
import { replaceDoc } from "../src/editor/replace";
import { DocModel } from "../src/model/model";

/**
 * Each case puts the cursor after a marker word, changes the document, and
 * says what must be next to the cursor afterwards.
 */
const cases: [string, string, string, string, string][] = [
  ["change before the cursor in the same paragraph", "one two three four\n", "ONE two three four\n", "three", "three| four"],
  ["change after the cursor in the same paragraph", "one two three four\n", "one two three FOUR\n", "two", "two| three"],
  ["changes on both sides of the cursor", "one two three four\n", "ONE two three FOUR and more\n", "two", "two| three"],
  ["a block inserted above", "one\n\ntwo three\n", "zero\n\none\n\ntwo three\n", "two", "two| three"],
  ["a block removed above", "zero\n\none\n\ntwo three\n", "one\n\ntwo three\n", "two", "two| three"],
  ["blocks changed above and below", "a\n\ntwo three\n\nb\n", "A!\n\ntwo three\n\nB!\n", "two", "two| three"],
  ["emphasis added around other words", "one two three four\n", "**one** two three *four*\n", "two", "two| three"],
  ["a change inside a list the cursor is in", "- one\n- two three\n- four\n", "- ONE\n- two three\n- FOUR\n", "two", "two| three"],
  ["a change in another cell of the table", "| a | b |\n|-|-|\n| two three | d |\n", "| A | b |\n|-|-|\n| two three | D |\n", "two", "two| three"],
  ["the paragraph becomes a heading", "one two three\n", "# one two three\n", "two", "two| three"],
  ["repeated text grows", "aa two three\n", "aaa two three\n", "two", "two| three"],
];

for (const [name, before, after, marker, want] of cases) {
  test(`cursor: ${name}`, () => {
    const from = new DocModel(before).doc;
    const to = new DocModel(after).doc;
    let pos = -1;
    from.descendants((node, at) => {
      if (pos < 0 && node.isText && node.text!.includes(marker)) pos = at + node.text!.indexOf(marker) + marker.length;
    });
    const state = EditorState.create({ doc: from });
    const tr = state.tr.setSelection(TextSelection.create(from, pos));
    replaceDoc(tr, to);
    assert.ok(tr.doc.eq(to), "the document is the new one");
    const head = tr.selection.head;
    const around = tr.doc.textBetween(Math.max(0, head - marker.length), head) + "|" + tr.doc.textBetween(head, Math.min(tr.doc.content.size, head + 6));
    assert.equal(around, want);
  });
}

test("replaceDoc reports what changed and nothing when equal", () => {
  const from = new DocModel("one two three\n\nfour\n").doc;
  const to = new DocModel("one 2 three\n\nfour five\n").doc;
  const tr = EditorState.create({ doc: from }).tr;
  const changed = replaceDoc(tr, to);
  assert.deepEqual(changed.map(([a, b]) => tr.doc.textBetween(a, b)), ["2", " five"]);

  const word = EditorState.create({ doc: new DocModel("the lazy dog\n").doc }).tr;
  const retyped = replaceDoc(word, new DocModel("the sleepy dog\n").doc);
  assert.deepEqual(retyped.map(([a, b]) => word.doc.textBetween(a, b)), ["sleep"], "nearby changes are one range");

  const none = EditorState.create({ doc: from }).tr;
  assert.deepEqual(replaceDoc(none, new DocModel("one two three\n\nfour\n").doc), []);
  assert.equal(none.docChanged, false);
});
