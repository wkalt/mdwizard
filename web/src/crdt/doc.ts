/*
A sequence CRDT over UTF-16 code units. This is the same algorithm as
internal/crdt in the Go server, and must behave identically: both are checked
against testdata/crdt/cases.json. See that package for how it works.
*/

/** Identifies one unit: [client, clock]. Client must be ASCII. */
export type ID = [string, number];

/** The unit of replication. See Op in internal/crdt/op.go. */
export interface Op {
  k: "i" | "d";
  id: ID;
  p?: ID;
  s?: string;
  n?: number;
  x?: boolean;
}

/** The effect of an op on the visible text. */
export interface Change {
  pos: number;
  del: number;
  ins: string;
}

interface Item {
  client: string;
  clock: number;
  parent: ID | undefined;
  text: string;
  n: number;
  dead: boolean;
}

function less(aClient: string, aClock: number, bClient: string, bClock: number): boolean {
  return aClock !== bClock ? aClock < bClock : aClient < bClient;
}

function units(op: Op): number {
  return op.k === "i" && !op.x ? (op.s ?? "").length : (op.n ?? 0);
}

/** One replica. */
export class Doc {
  private items: Item[] = [];
  private clock = 0;
  private waiting: Op[] = [];

  constructor(readonly client: string) {}

  /** Builds a replica from a whole state, trusting it to be in document order. */
  static load(client: string, state: Op[]): Doc {
    const d = new Doc(client);
    for (const op of state) {
      const n = units(op);
      d.items.push({ client: op.id[0], clock: op.id[1], parent: op.p, text: op.x ? "" : (op.s ?? ""), n, dead: !!op.x });
      d.clock = Math.max(d.clock, op.id[1] + n - 1);
    }
    return d;
  }

  text(): string {
    let out = "";
    for (const it of this.items) if (!it.dead) out += it.text;
    return out;
  }

  get length(): number {
    return this.offset(this.items.length);
  }

  get pending(): number {
    return this.waiting.length;
  }

  private find(client: string, clock: number): [number, number] | undefined {
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i];
      if (it.client === client && clock >= it.clock && clock < it.clock + it.n) return [i, clock - it.clock];
    }
    return undefined;
  }

  private offset(idx: number): number {
    let pos = 0;
    for (let i = 0; i < idx; i++) if (!this.items[i].dead) pos += this.items[i].n;
    return pos;
  }

  /** Makes a new item begin at unit off of item idx. */
  private split(idx: number, off: number): void {
    const left = this.items[idx];
    const right: Item = {
      client: left.client,
      clock: left.clock + off,
      parent: [left.client, left.clock + off - 1],
      text: left.dead ? "" : left.text.slice(off),
      n: left.n - off,
      dead: left.dead,
    };
    if (!left.dead) left.text = left.text.slice(0, off);
    left.n = off;
    this.items.splice(idx + 1, 0, right);
  }

  private locate(pos: number): [number, number] | undefined {
    for (let i = 0; i < this.items.length; i++) {
      const it = this.items[i];
      if (it.dead) continue;
      if (pos < it.n) return [i, pos];
      pos -= it.n;
    }
    return undefined;
  }

  /** The ID of the visible unit at pos. */
  idAt(pos: number): ID | undefined {
    const at = this.locate(pos);
    if (!at) return undefined;
    const it = this.items[at[0]];
    return [it.client, it.clock + at[1]];
  }

  /**
   * The visible position of a unit. For a deleted unit it is the position the
   * unit would occupy, with alive false.
   */
  posOf(id: ID): { pos: number; alive: boolean } | undefined {
    const at = this.find(id[0], id[1]);
    if (!at) return undefined;
    if (this.items[at[0]].dead) return { pos: this.offset(at[0]), alive: false };
    return { pos: this.offset(at[0]) + at[1], alive: true };
  }

  /** Adds text at a visible position and returns the op to replicate. */
  insert(pos: number, text: string): Op | undefined {
    if (text === "") return undefined;
    const op: Op = { k: "i", id: [this.client, this.clock + 1], s: text };
    if (pos > 0) {
      const parent = this.idAt(pos - 1);
      if (!parent) return undefined;
      op.p = parent;
    }
    this.apply(op);
    return op;
  }

  /** Removes n visible units at pos and returns the ops to replicate. */
  delete(pos: number, n: number): Op[] {
    const ops: Op[] = [];
    while (n > 0) {
      const at = this.locate(pos);
      if (!at) break;
      const it = this.items[at[0]];
      const take = Math.min(n, it.n - at[1]);
      const op: Op = { k: "d", id: [it.client, it.clock + at[1]], n: take };
      ops.push(op);
      this.apply(op);
      n -= take;
    }
    return ops;
  }

  /**
   * Integrates an op from any replica. Ops may arrive in any order and more
   * than once; one whose dependencies are missing waits for them.
   */
  apply(op: Op): Change[] {
    const changes = this.attempt(op);
    if (!changes) {
      this.waiting.push(op);
      return [];
    }
    return changes.concat(this.drain());
  }

  private drain(): Change[] {
    const out: Change[] = [];
    for (let progress = true; progress; ) {
      progress = false;
      const waiting = this.waiting;
      this.waiting = [];
      for (const op of waiting) {
        const changes = this.attempt(op);
        if (!changes) {
          this.waiting.push(op);
          continue;
        }
        out.push(...changes);
        progress = true;
      }
    }
    return out;
  }

  private attempt(op: Op): Change[] | undefined {
    return op.k === "i" ? this.insertOp(op) : this.removeOp(op);
  }

  /** How many leading units of a run are already here. Always a prefix. */
  private have(client: string, clock: number, n: number): number {
    let k = 0;
    while (k < n) {
      const at = this.find(client, clock + k);
      if (!at) break;
      k += this.items[at[0]].n - at[1];
    }
    return Math.min(k, n);
  }

  private insertOp(op: Op): Change[] | undefined {
    const n = units(op);
    const k = this.have(op.id[0], op.id[1], n);
    let changes: Change[] = [];
    if (k < n) {
      const done = this.integrate(op, k, n);
      if (!done) return undefined;
      changes = done;
    }
    if (op.x) changes = changes.concat(this.kill(op.id[0], op.id[1], n));
    return changes;
  }

  /** Places units k..n of the run described by op. */
  private integrate(op: Op, k: number, n: number): Change[] | undefined {
    const parent: ID | undefined = k > 0 ? [op.id[0], op.id[1] + k - 1] : op.p;
    let at = 0;
    if (parent) {
      const found = this.find(parent[0], parent[1]);
      if (!found) return undefined;
      if (found[1] < this.items[found[0]].n - 1) this.split(found[0], found[1] + 1);
      at = found[0] + 1;
    }
    const client = op.id[0];
    const clock = op.id[1] + k;
    while (at < this.items.length && less(client, clock, this.items[at].client, this.items[at].clock)) at++;
    const text = op.x ? "" : (op.s ?? "").slice(k);
    this.items.splice(at, 0, { client, clock, parent, text, n: n - k, dead: !!op.x });
    this.clock = Math.max(this.clock, op.id[1] + n - 1);
    return op.x ? [] : [{ pos: this.offset(at), del: 0, ins: text }];
  }

  private removeOp(op: Op): Change[] | undefined {
    const n = op.n ?? 0;
    if (this.have(op.id[0], op.id[1], n) < n) return undefined;
    return this.kill(op.id[0], op.id[1], n);
  }

  /** Marks n present units starting at an ID as deleted. */
  private kill(client: string, clock: number, n: number): Change[] {
    const changes: Change[] = [];
    for (let k = 0; k < n; ) {
      let [idx, off] = this.find(client, clock + k)!;
      if (off > 0) {
        this.split(idx, off);
        idx++;
      }
      if (this.items[idx].n > n - k) this.split(idx, n - k);
      const it = this.items[idx];
      if (!it.dead) {
        changes.push({ pos: this.offset(idx), del: it.n, ins: "" });
        it.dead = true;
        it.text = "";
      }
      k += it.n;
    }
    return changes;
  }

  /** The whole replica as insert ops in document order. */
  state(): Op[] {
    return this.items.map((it) => {
      const op: Op = { k: "i", id: [it.client, it.clock] };
      if (it.parent) op.p = it.parent;
      if (it.dead) {
        op.x = true;
        op.n = it.n;
      } else {
        op.s = it.text;
      }
      return op;
    });
  }
}

/** Replays changes over text. */
export function applyChanges(text: string, changes: Change[]): string {
  for (const c of changes) text = text.slice(0, c.pos) + c.ins + text.slice(c.pos + c.del);
  return text;
}
