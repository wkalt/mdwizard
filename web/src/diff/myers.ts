/*
Linear-space Myers diff. This mirrors internal/diff/myers.go; see there for
how the middle-snake search works.
*/

/** Replace a[a0:a1] with b[b0:b1]. Edits are in order and never touch. */
export interface Edit {
  a0: number;
  a1: number;
  b0: number;
  b1: number;
}

// Past this search depth a range is reported as one wholesale replacement.
const MAX_D = 4000;

interface Span {
  a0: number;
  a1: number;
  b0: number;
  b1: number;
}

class Differ {
  delA: Uint8Array;
  insB: Uint8Array;
  vf: Int32Array;
  vb: Int32Array;

  constructor(
    readonly a: string[],
    readonly b: string[],
  ) {
    const size = 2 * (a.length + b.length) + 4;
    this.delA = new Uint8Array(a.length);
    this.insB = new Uint8Array(b.length);
    this.vf = new Int32Array(size);
    this.vb = new Int32Array(size);
  }

  run(): void {
    const stack: Span[] = [{ a0: 0, a1: this.a.length, b0: 0, b1: this.b.length }];
    while (stack.length > 0) {
      const s = this.trim(stack.pop()!);
      if (s.a0 === s.a1 || s.b0 === s.b1) {
        this.mark(s);
        continue;
      }
      const mid = this.middle(s);
      if (!mid) {
        this.mark(s);
        continue;
      }
      stack.push({ a0: mid[0], a1: s.a1, b0: mid[1], b1: s.b1 }, { a0: s.a0, a1: mid[0], b0: s.b0, b1: mid[1] });
    }
  }

  private trim(s: Span): Span {
    const { a, b } = this;
    while (s.a0 < s.a1 && s.b0 < s.b1 && a[s.a0] === b[s.b0]) {
      s.a0++;
      s.b0++;
    }
    while (s.a1 > s.a0 && s.b1 > s.b0 && a[s.a1 - 1] === b[s.b1 - 1]) {
      s.a1--;
      s.b1--;
    }
    return s;
  }

  private mark(s: Span): void {
    this.delA.fill(1, s.a0, s.a1);
    this.insB.fill(1, s.b0, s.b1);
  }

  private middle(s: Span): [number, number] | undefined {
    const n = s.a1 - s.a0;
    const m = s.b1 - s.b0;
    const delta = n - m;
    const odd = (delta & 1) !== 0;
    const limit = (n + m + 1) >> 1;
    const off = limit + 1;
    this.vf[off + 1] = 0;
    this.vb[off + 1] = 0;
    for (let depth = 0; depth <= limit; depth++) {
      if (depth > MAX_D) return undefined;
      const hit = this.forward(s, depth, off, delta, odd) ?? this.backward(s, depth, off, delta, odd);
      if (hit) return hit;
    }
    return undefined;
  }

  private forward(s: Span, depth: number, off: number, delta: number, odd: boolean): [number, number] | undefined {
    const { a, b, vf, vb } = this;
    const n = s.a1 - s.a0;
    const m = s.b1 - s.b0;
    for (let k = -depth; k <= depth; k += 2) {
      let x = step(vf, off, k, depth);
      let y = x - k;
      while (x < n && y < m && a[s.a0 + x] === b[s.b0 + y]) {
        x++;
        y++;
      }
      vf[off + k] = x;
      const kb = delta - k;
      if (odd && kb >= -(depth - 1) && kb <= depth - 1 && x + vb[off + kb] >= n) return [s.a0 + x, s.b0 + y];
    }
    return undefined;
  }

  private backward(s: Span, depth: number, off: number, delta: number, odd: boolean): [number, number] | undefined {
    const { a, b, vf, vb } = this;
    const n = s.a1 - s.a0;
    const m = s.b1 - s.b0;
    for (let k = -depth; k <= depth; k += 2) {
      let x = step(vb, off, k, depth);
      let y = x - k;
      while (x < n && y < m && a[s.a1 - 1 - x] === b[s.b1 - 1 - y]) {
        x++;
        y++;
      }
      vb[off + k] = x;
      const kf = delta - k;
      if (!odd && kf >= -depth && kf <= depth && x + vf[off + kf] >= n) return [s.a1 - x, s.b1 - y];
    }
    return undefined;
  }

  edits(): Edit[] {
    const { a, b, delA, insB } = this;
    const out: Edit[] = [];
    let i = 0;
    let j = 0;
    while (i < a.length || j < b.length) {
      if (i < a.length && j < b.length && !delA[i] && !insB[j]) {
        i++;
        j++;
        continue;
      }
      const e: Edit = { a0: i, a1: i, b0: j, b1: j };
      while (i < a.length && delA[i]) i++;
      while (j < b.length && insB[j]) j++;
      e.a1 = i;
      e.b1 = j;
      out.push(e);
    }
    return out;
  }
}

function step(v: Int32Array, off: number, k: number, depth: number): number {
  if (k === -depth || (k !== depth && v[off + k - 1] < v[off + k + 1])) return v[off + k + 1];
  return v[off + k - 1] + 1;
}

/** The edits that turn a into b. */
export function diffSlices(a: string[], b: string[]): Edit[] {
  const d = new Differ(a, b);
  d.run();
  return d.edits();
}
