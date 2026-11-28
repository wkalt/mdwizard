import { Plugin, PluginKey } from "prosemirror-state";
import { Decoration, DecorationSet } from "prosemirror-view";

/** A thread's highlight: editor ranges, and whether it is the selected one. */
export interface Highlight {
  id: number;
  ranges: [number, number][];
  active: boolean;
}

interface State {
  threads: DecorationSet;
  flash: DecorationSet;
}

interface Meta {
  threads?: Highlight[];
  flash?: { from: number; to: number } | null;
}

export const marksKey = new PluginKey<State>("mdwizard-marks");

function threadSet(doc: Parameters<typeof DecorationSet.create>[0], list: Highlight[]): DecorationSet {
  const out: Decoration[] = [];
  for (const h of list) {
    for (const [from, to] of h.ranges) {
      if (to <= from || to > doc.content.size) continue;
      const cls = h.active ? "thread-mark active" : "thread-mark";
      out.push(Decoration.inline(from, to, { class: cls, "data-thread": String(h.id) }));
    }
  }
  return DecorationSet.create(doc, out);
}

/**
 * Decorations that are not part of the document: the highlights of comment
 * threads, and a brief mark on text that has just changed from elsewhere.
 * Both are set by meta on a transaction and mapped through edits between
 * times.
 */
export function marksPlugin(): Plugin<State> {
  return new Plugin<State>({
    key: marksKey,
    state: {
      init: () => ({ threads: DecorationSet.empty, flash: DecorationSet.empty }),
      apply(tr, old) {
        const meta = tr.getMeta(marksKey) as Meta | undefined;
        let threads = old.threads.map(tr.mapping, tr.doc);
        let flash = old.flash.map(tr.mapping, tr.doc);
        if (meta?.threads) threads = threadSet(tr.doc, meta.threads);
        if (meta?.flash === null) flash = DecorationSet.empty;
        else if (meta?.flash && meta.flash.to > meta.flash.from) {
          flash = flash.add(tr.doc, [Decoration.inline(meta.flash.from, meta.flash.to, { class: "remote-change" })]);
        }
        return { threads, flash };
      },
    },
    props: {
      decorations(state) {
        const s = this.getState(state)!;
        return s.threads.add(state.doc, s.flash.find());
      },
    },
  });
}
