import { Doc, type ID, type Op } from "../crdt/doc";
import type { TextEdit } from "../diff/text";
import type { Connection, ServerEvent } from "./connection";

interface Callbacks {
  /** The document arrived for the first time. */
  onLoad(text: string): void;
  /** The text changed because of something that was not typed here. */
  onRemote(text: string): void;
  /** Whether everything typed here is stored may have changed. */
  onStatus(): void;
}

interface Pending {
  id: number;
  ops: Op[];
}

/**
 * One document's replica and its link to the server.
 *
 * Local edits are applied to the replica at once and sent as a numbered
 * batch. A batch stays in the queue until the server echoes it back, which
 * means it is stored; whatever is still queued is sent again after a
 * reconnect. Resending is safe because applying an op twice does nothing.
 * So the editor keeps working with no connection, and catches up when one
 * returns.
 */
export class DocSync {
  crdt: Doc | null = null;
  private seq = 0;
  private queue: Pending[] = [];
  private nextID = 1;

  constructor(
    private conn: Connection,
    readonly path: string,
    private callbacks: Callbacks,
  ) {}

  /** Asks the server for the document, or for what was missed since seq. */
  open(): void {
    this.conn.send({ t: "open", path: this.path, have: this.crdt ? this.seq : 0 });
  }

  leave(): void {
    this.conn.send({ t: "leave", path: this.path });
  }

  /** Whether everything typed here has been stored by the server. */
  get saved(): boolean {
    return this.queue.length === 0;
  }

  /** Applies edits made in the editor. They all refer to the text before any of them. */
  local(edits: TextEdit[]): void {
    const crdt = this.crdt;
    if (!crdt) return;
    const ops: Op[] = [];
    for (let i = edits.length - 1; i >= 0; i--) {
      const e = edits[i];
      ops.push(...crdt.delete(e.pos, e.del));
      const op = crdt.insert(e.pos, e.ins);
      if (op) ops.push(op);
    }
    if (ops.length === 0) return;
    const batch = { id: this.nextID++, ops };
    this.queue.push(batch);
    this.conn.send({ t: "ops", path: this.path, ...batch });
    this.callbacks.onStatus();
  }

  private resend(): void {
    for (const batch of this.queue) this.conn.send({ t: "ops", path: this.path, ...batch });
  }

  private apply(ops: Op[]): boolean {
    let changed = false;
    for (const op of ops) changed = this.crdt!.apply(op).length > 0 || changed;
    return changed;
  }

  receive(ev: ServerEvent): void {
    if (ev.path !== this.path) return;
    switch (ev.t) {
      case "doc":
        // An empty document arrives with no state at all.
        return this.whole((ev.state ?? []) as Op[], ev.seq ?? 0);
      case "sync": {
        if (!this.crdt) return;
        let changed = false;
        for (const b of ev.batches ?? []) changed = this.apply(b.ops as Op[]) || changed;
        this.caughtUp(ev.seq ?? this.seq, changed);
        return;
      }
      case "ops": {
        const b = ev.batch;
        if (!this.crdt || !b) return;
        if (b.origin === this.conn.client) {
          this.queue = this.queue.filter((q) => q.id !== b.id);
          this.callbacks.onStatus();
        }
        const changed = this.apply(b.ops as Op[]);
        this.seq = Math.max(this.seq, b.seq);
        if (changed) this.callbacks.onRemote(this.crdt.text());
      }
    }
  }

  /** A whole state: the first load, or a merge after the server lost our place. */
  private whole(state: Op[], seq: number): void {
    if (!this.crdt) {
      this.crdt = Doc.load(this.conn.client, state);
      this.seq = seq;
      this.callbacks.onLoad(this.crdt.text());
      return;
    }
    this.caughtUp(seq, this.apply(state));
  }

  private caughtUp(seq: number, changed: boolean): void {
    this.seq = seq;
    this.resend();
    if (changed) this.callbacks.onRemote(this.crdt!.text());
  }

  /** The IDs of the first and last unit of source range [lo, hi). */
  anchor(lo: number, hi: number): { start: ID; end: ID } | undefined {
    const start = this.crdt?.idAt(lo);
    const end = this.crdt?.idAt(hi - 1);
    return start && end && hi > lo ? { start, end } : undefined;
  }

  /**
   * The source range an anchor covers now. As on the server, a deleted end
   * closes the range in on what is left; an empty range means there is
   * nothing left to show.
   */
  range(start: ID, end: ID): [number, number] | undefined {
    const s = this.crdt?.posOf(start);
    const e = this.crdt?.posOf(end);
    if (!s || !e) return undefined;
    const hi = e.alive ? e.pos + 1 : e.pos;
    return hi > s.pos ? [s.pos, hi] : undefined;
  }
}
