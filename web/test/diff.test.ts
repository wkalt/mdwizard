import assert from "node:assert/strict";
import { test } from "node:test";
import { merge3 } from "../src/diff/merge";
import { diffSlices } from "../src/diff/myers";
import { applyEdits, diffText, tokens, type TextEdit } from "../src/diff/text";

function rng(seed: number): (n: number) => number {
  let s = seed + 1;
  return (n) => {
    s = (s * 1103515245 + 12345) & 0x7fffffff;
    return s % n;
  };
}

function lcs(a: string[], b: string[]): number {
  let prev = new Array<number>(b.length + 1).fill(0);
  for (const x of a) {
    const cur = new Array<number>(b.length + 1).fill(0);
    b.forEach((y, j) => (cur[j + 1] = x === y ? prev[j] + 1 : Math.max(cur[j], prev[j + 1])));
    prev = cur;
  }
  return prev[b.length];
}

test("diffSlices is minimal and correct on random input", () => {
  const rand = rng(1);
  for (let n = 0; n < 2000; n++) {
    const gen = () => Array.from({ length: rand(24) }, () => "abc"[rand(3)]);
    const a = gen();
    const b = gen();
    const edits = diffSlices(a, b);
    const out: string[] = [];
    let at = 0;
    let changed = 0;
    for (const e of edits) {
      out.push(...a.slice(at, e.a0), ...b.slice(e.b0, e.b1));
      at = e.a1;
      changed += e.a1 - e.a0 + (e.b1 - e.b0);
    }
    out.push(...a.slice(at));
    assert.deepEqual(out, b);
    assert.equal(changed, a.length + b.length - 2 * lcs(a, b));
  }
});

test("tokens", () => {
  const table: [string, string, string[]][] = [
    ["empty", "", []],
    ["words and spaces", "foo  bar", ["foo", "  ", "bar"]],
    ["punctuation is per character", "a.,b", ["a", ".", ",", "b"]],
    ["newlines are per character", "a\n\nb", ["a", "\n", "\n", "b"]],
    ["non-ascii letters", "héllo wörld", ["héllo", " ", "wörld"]],
    ["astral character stays whole", "a😀b", ["a", "😀", "b"]],
  ];
  for (const [name, input, want] of table) assert.deepEqual(tokens(input), want, name);
});

test("diffText", () => {
  const table: [string, string, string, TextEdit[]][] = [
    ["no change", "one two\n", "one two\n", []],
    ["replace a word", "one two three\n", "one 2 three\n", [{ pos: 4, del: 3, ins: "2" }]],
    ["insert a line", "a\nc\n", "a\nb\nc\n", [{ pos: 2, del: 0, ins: "b\n" }]],
    ["offsets count utf-16 units", "😀 old\n", "😀 new\n", [{ pos: 3, del: 3, ins: "new" }]],
    [
      "edits on two lines",
      "aa bb\ncc dd\n",
      "aa xx\ncc yy\n",
      [
        { pos: 3, del: 2, ins: "xx" },
        { pos: 9, del: 2, ins: "yy" },
      ],
    ],
  ];
  for (const [name, a, b, want] of table) {
    const got = diffText(a, b);
    assert.deepEqual(got, want, name);
    assert.equal(applyEdits(a, got), b, name);
  }
});

test("diffText round trips random text", () => {
  const rand = rng(2);
  const pool = ["alpha", "beta", "😀", " ", "\n", ".", "gamma", "  "];
  const gen = () => Array.from({ length: rand(40) }, () => pool[rand(pool.length)]).join("");
  for (let n = 0; n < 1500; n++) {
    const a = gen();
    const b = gen();
    assert.equal(applyEdits(a, diffText(a, b)), b);
  }
});

test("merge3", () => {
  const table: [string, string, string, string, "both" | "theirs", string][] = [
    ["only theirs changed", "a b c\n", "a b c\n", "a X c\n", "both", "a X c\n"],
    ["only ours changed", "a b c\n", "a Y c\n", "a b c\n", "both", "a Y c\n"],
    ["different words of one line", "one two three\n", "ONE two three\n", "one two THREE\n", "both", "ONE two THREE\n"],
    ["same change on both sides", "a b\n", "a c\n", "a c\n", "both", "a c\n"],
    ["conflict keeping both", "a b c\n", "a ours c\n", "a theirs c\n", "both", "a ourstheirs c\n"],
    ["conflict where theirs wins", "a b c\n", "a ours c\n", "a theirs c\n", "theirs", "a theirs c\n"],
    ["inserts at one place keep both", "a\n", "a\nours\n", "a\ntheirs\n", "both", "a\nours\ntheirs\n"],
  ];
  for (const [name, base, ours, theirs, conflict, want] of table) {
    assert.equal(merge3(base, ours, theirs, conflict), want, name);
  }
});
