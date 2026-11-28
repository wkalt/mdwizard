/**
 * A stretch of a block that maps between editor positions and source
 * offsets. pm is relative to the block's position in the document, src to the
 * start of the block's source. Text maps unit for unit; an atom such as an
 * image is one editor position standing for a longer piece of source.
 */
export interface Span {
  pm: number;
  pmLen: number;
  src: number;
  srcLen: number;
}

/**
 * Lines up the text of a node with the source it came from. They differ
 * wherever the source uses an escape or a character reference, so the result
 * is one span per run that matches unit for unit.
 */
export function alignText(source: string, value: string, pm: number, src: number, out: Span[]): void {
  let i = 0;
  let j = 0;
  let run = 0;
  const close = () => {
    if (run > 0) out.push({ pm: pm + j - run, pmLen: run, src: src + i - run, srcLen: run });
    run = 0;
  };
  while (i < source.length && j < value.length) {
    const s = source[i];
    const v = value[j];
    if (s === v || (v === " " && s === "\n")) {
      run++;
      i++;
      j++;
      continue;
    }
    close();
    if (s === "\\" && source[i + 1] === v) {
      i++;
      continue;
    }
    const semi = s === "&" ? source.indexOf(";", i) : -1;
    if (semi > i && semi - i <= 32) {
      i = semi + 1;
      j += value.codePointAt(j)! > 0xffff ? 2 : 1;
      continue;
    }
    const again = source.indexOf(v, i);
    if (again < 0 || again - i > 80) return;
    i = again;
  }
  close();
}

/** Lines up a code block's text with its source, one line at a time. */
export function alignLines(source: string, value: string, pm: number, src: number, out: Span[]): void {
  let from = 0;
  let at = pm;
  for (const line of value.split("\n")) {
    const found = line === "" ? -1 : source.indexOf(line, from);
    if (found >= 0) {
      out.push({ pm: at, pmLen: line.length, src: src + found, srcLen: line.length });
      from = found + line.length;
    }
    at += line.length + 1;
  }
}

/**
 * The source offset for an editor position inside a block. A position on
 * the boundary between two spans belongs to the one after it when it starts
 * a range (bias 1) and the one before it when it ends one (bias -1); that
 * keeps markup between the two out of the range.
 */
export function toSrc(spans: Span[], pm: number, bias: -1 | 1, srcEnd: number): number {
  let before = 0;
  let after = srcEnd;
  let foundAfter = false;
  let edge: number | undefined;
  for (const s of spans) {
    const end = s.pm + s.pmLen;
    const exact = s.pmLen === s.srcLen;
    if (pm > s.pm && pm < end) return exact ? s.src + (pm - s.pm) : s.src + s.srcLen;
    if (pm === s.pm && s.pmLen > 0) {
      if (bias > 0) return s.src;
      edge ??= s.src;
    }
    if (pm === end && s.pmLen > 0) {
      if (bias < 0) return s.src + s.srcLen;
      edge ??= s.src + s.srcLen;
    }
    if (end < pm) before = s.src + s.srcLen;
    else if (s.pm > pm && !foundAfter) {
      after = s.src;
      foundAfter = true;
    }
  }
  if (edge !== undefined) return edge;
  return bias < 0 ? before : after;
}

/** The editor ranges, relative to the block, covering source [lo, hi). */
export function toPM(spans: Span[], lo: number, hi: number): [number, number][] {
  const out: [number, number][] = [];
  for (const s of spans) {
    const a = Math.max(lo, s.src);
    const b = Math.min(hi, s.src + s.srcLen);
    if (a >= b) continue;
    if (s.pmLen === s.srcLen) out.push([s.pm + (a - s.src), s.pm + (b - s.src)]);
    else out.push([s.pm, s.pm + s.pmLen]);
  }
  return out;
}
