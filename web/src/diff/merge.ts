import { diffText, type TextEdit } from "./text";

/**
 * What to do where both sides changed the same place. "both" keeps our text
 * and adds what theirs inserted; "theirs" lets their side of the region win.
 */
export type Conflict = "both" | "theirs";

// A maximal group of edits from both sides that touch each other.
interface Cluster {
  start: number;
  end: number;
  i: number;
  j: number;
}

function nextCluster(eo: TextEdit[], et: TextEdit[], i: number, j: number): Cluster {
  const first = j >= et.length || (i < eo.length && eo[i].pos <= et[j].pos) ? eo[i] : et[j];
  const c: Cluster = { start: first.pos, end: first.pos + first.del, i, j };
  for (let grown = true; grown; ) {
    grown = false;
    while (c.i < eo.length && eo[c.i].pos <= c.end) {
      c.end = Math.max(c.end, eo[c.i].pos + eo[c.i].del);
      c.i++;
      grown = true;
    }
    while (c.j < et.length && et[c.j].pos <= c.end) {
      c.end = Math.max(c.end, et[c.j].pos + et[c.j].del);
      c.j++;
      grown = true;
    }
  }
  return c;
}

// The cluster's region of base with one side's edits applied.
function side(base: string, c: Cluster, edits: TextEdit[]): string {
  let out = "";
  let at = c.start;
  for (const e of edits) {
    out += base.slice(at, e.pos) + e.ins;
    at = e.pos + e.del;
  }
  return out + base.slice(at, c.end);
}

function resolve(base: string, c: Cluster, eo: TextEdit[], et: TextEdit[], conflict: Conflict): string {
  if (et.length === 0) return side(base, c, eo);
  if (eo.length === 0) return side(base, c, et);
  const mine = side(base, c, eo);
  const yours = side(base, c, et);
  if (mine === yours || conflict === "theirs") return yours;
  return mine + et.map((e) => e.ins).join("");
}

/**
 * Applies to ours the changes that theirs made relative to base. Changes that
 * do not touch each other are both applied; see Conflict for the rest.
 */
export function merge3(base: string, ours: string, theirs: string, conflict: Conflict): string {
  const eo = diffText(base, ours);
  const et = diffText(base, theirs);
  let out = "";
  let at = 0;
  let i = 0;
  let j = 0;
  while (i < eo.length || j < et.length) {
    const c = nextCluster(eo, et, i, j);
    out += base.slice(at, c.start) + resolve(base, c, eo.slice(i, c.i), et.slice(j, c.j), conflict);
    at = c.end;
    i = c.i;
    j = c.j;
  }
  return out + base.slice(at);
}
