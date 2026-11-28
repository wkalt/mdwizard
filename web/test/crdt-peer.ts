/*
A replica driven over stdio, one JSON command per line. The Go test
TestCrossLanguageConvergence uses it to mix this implementation with the Go
one in a single randomized run.
*/
import { createInterface } from "node:readline";
import { Doc, type Op } from "../src/crdt/doc";

let doc = new Doc("x");

type Command =
  | { cmd: "new"; client: string }
  | { cmd: "insert"; pos: number; text: string }
  | { cmd: "delete"; pos: number; n: number }
  | { cmd: "apply"; op: Op }
  | { cmd: "text" };

function run(c: Command): unknown {
  switch (c.cmd) {
    case "new":
      doc = new Doc(c.client);
      return {};
    case "insert": {
      const op = doc.insert(c.pos, c.text);
      return { ops: op ? [op] : [] };
    }
    case "delete":
      return { ops: doc.delete(c.pos, c.n) };
    case "apply":
      doc.apply(c.op);
      return {};
    case "text":
      return { text: doc.text(), len: doc.length, pending: doc.pending };
  }
}

createInterface({ input: process.stdin }).on("line", (line) => {
  process.stdout.write(JSON.stringify(run(JSON.parse(line))) + "\n");
});
