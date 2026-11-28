import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { applyChanges, Doc, type Op } from "../src/crdt/doc";

// Shared with the Go tests; see internal/crdt/crdt_test.go for the format.
interface Case {
  name: string;
  client?: string;
  ops?: Op[];
  local?: [string, number, string | number][];
  localOps?: Op[];
  text: string;
}

const cases: Case[] = JSON.parse(readFileSync("../testdata/crdt/cases.json", "utf8"));

function runLocal(d: Doc, edits: Case["local"]): Op[] {
  const ops: Op[] = [];
  for (const e of edits ?? []) {
    if (e[0] === "i") {
      const op = d.insert(e[1], e[2] as string);
      if (op) ops.push(op);
      continue;
    }
    ops.push(...d.delete(e[1], e[2] as number));
  }
  return ops;
}

for (const c of cases) {
  test(`conformance: ${c.name}`, () => {
    if (!c.local) {
      const d = new Doc("t");
      let text = "";
      for (const op of c.ops ?? []) text = applyChanges(text, d.apply(op));
      assert.equal(d.text(), c.text);
      assert.equal(text, c.text, "reported changes must rebuild the text");
      assert.equal(d.pending, 0);
      return;
    }
    const d = new Doc(c.client!);
    let want = c.ops;
    if (c.localOps) {
      want = c.localOps;
      for (const op of c.ops ?? []) d.apply(op);
    }
    assert.deepEqual(runLocal(d, c.local), want);
    assert.equal(d.text(), c.text);
  });
}

// A small deterministic generator, so failures can be replayed by seed.
function rng(seed: number): (n: number) => number {
  let s = seed + 1;
  return (n) => {
    s = (s * 1103515245 + 12345) & 0x7fffffff;
    return s % n;
  };
}

function edit(d: Doc, rand: (n: number) => number): Op[] {
  const n = d.length;
  if (n > 0 && rand(3) === 0) {
    const pos = rand(n);
    return d.delete(pos, 1 + rand(Math.min(4, n - pos)));
  }
  const words = ["a", "bc", "def ", "\n", "😀", "ghij"];
  const op = d.insert(rand(n + 1), words[rand(words.length)]);
  return op ? [op] : [];
}

test("replicas converge under random order, delay and duplication", () => {
  for (let seed = 0; seed < 200; seed++) {
    const rand = rng(seed);
    const docs = [new Doc("a"), new Doc("b"), new Doc("c")];
    const inbox: Op[][] = [[], [], []];
    for (let round = 0; round < 60; round++) {
      const from = rand(3);
      for (const op of edit(docs[from], rand)) {
        docs.forEach((_, i) => {
          if (i === from) return;
          inbox[i].push(op);
          if (rand(10) === 0) inbox[i].push(op);
        });
      }
      docs.forEach((d, i) => {
        while (inbox[i].length > 0 && rand(3) === 0) d.apply(inbox[i].splice(rand(inbox[i].length), 1)[0]);
      });
    }
    docs.forEach((d, i) => {
      while (inbox[i].length > 0) d.apply(inbox[i].splice(rand(inbox[i].length), 1)[0]);
      assert.equal(d.pending, 0, `seed ${seed}`);
    });
    assert.equal(docs[1].text(), docs[0].text(), `seed ${seed}`);
    assert.equal(docs[2].text(), docs[0].text(), `seed ${seed}`);
  }
});

test("state round trips and merges into a diverged replica", () => {
  const server = new Doc("s");
  const tab = new Doc("t");
  tab.apply(server.insert(0, "one two three")!);
  server.delete(4, 4);
  const mine = tab.insert(13, "!")!;
  for (const op of server.state()) tab.apply(op);
  server.apply(mine);
  assert.equal(server.text(), "one three!");
  assert.equal(tab.text(), server.text());

  const loaded = Doc.load("x", server.state());
  assert.equal(loaded.text(), server.text());
  assert.deepEqual(loaded.state(), server.state());
});

test("positions", () => {
  const d = new Doc("a");
  d.insert(0, "hello world");
  d.delete(5, 1);
  const table: [string, [string, number], { pos: number; alive: boolean } | undefined][] = [
    ["first unit", ["a", 1], { pos: 0, alive: true }],
    ["deleted unit keeps its place", ["a", 6], { pos: 5, alive: false }],
    ["unit after the deletion shifts", ["a", 7], { pos: 5, alive: true }],
    ["unknown unit", ["z", 1], undefined],
  ];
  for (const [name, id, want] of table) assert.deepEqual(d.posOf(id), want, name);
  assert.deepEqual(d.idAt(5), ["a", 7]);
  assert.equal(d.idAt(10), undefined);
});
