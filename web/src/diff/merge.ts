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

/*
Edits that only touch (one ends where the other begins) are a conflict when
both sides' text is to be kept, because there is no telling which comes
first. When theirs simply wins a conflict it is better not to call it one:
they are applied one after the other, and both take effect.
*/
function nextCluster(eo: TextEdit[], et: TextEdit[], i: number, j: number, touching: boolean): Cluster {
  const first = j >= et.length || (i < eo.length && eo[i].pos <= et[j].pos) ? eo[i] : et[j];
  const c: Cluster = { start: first.pos, end: first.pos + first.del, i, j };
  if (first === eo[i]) c.i++;
  else c.j++;
  const joins = (e: TextEdit) => (touching ? e.pos <= c.end : e.pos < c.end);
  for (let grown = true; grown; ) {
    grown = false;
    while (c.i < eo.length && joins(eo[c.i])) {
      c.end = Math.max(c.end, eo[c.i].pos + eo[c.i].del);
      c.i++;
      grown = true;
    }
    while (c.j < et.length && joins(et[c.j])) {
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
    const c = nextCluster(eo, et, i, j, conflict === "both");
    out += base.slice(at, c.start) + resolve(base, c, eo.slice(i, c.i), et.slice(j, c.j), conflict);
    at = c.end;
    i = c.i;
    j = c.j;
  }
  return out + base.slice(at);
}
