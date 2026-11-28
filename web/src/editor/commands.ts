import { lift, setBlockType, toggleMark, wrapIn } from "prosemirror-commands";
import type { MarkType, NodeType, Node as PMNode } from "prosemirror-model";
import { liftListItem, splitListItem, wrapInList } from "prosemirror-schema-list";
import { TextSelection, type Command, type EditorState, type Transaction } from "prosemirror-state";
import { schema } from "../markdown/schema";

const { nodes, marks } = schema;

export function markActive(state: EditorState, type: MarkType): boolean {
  const { from, $from, to, empty } = state.selection;
  if (empty) return !!type.isInSet(state.storedMarks ?? $from.marks());
  return state.doc.rangeHasMark(from, to, type);
}

/** The nearest ancestor of the selection of the given type, with its depth. */
export function ancestor(state: EditorState, type: NodeType): { node: PMNode; depth: number; pos: number } | undefined {
  const { $from } = state.selection;
  for (let d = $from.depth; d > 0; d--) {
    if ($from.node(d).type === type) return { node: $from.node(d), depth: d, pos: $from.before(d) };
  }
  return undefined;
}

export function blockActive(state: EditorState, type: NodeType, attrs?: Record<string, unknown>): boolean {
  const { $from } = state.selection;
  const node = $from.parent;
  if (node.type !== type) return !!ancestor(state, type) && !attrs;
  return !attrs || Object.entries(attrs).every(([k, v]) => node.attrs[k] === v);
}

/** Sets the block type, or turns it back into a paragraph if it already is that. */
export function toggleBlock(type: NodeType, attrs?: Record<string, unknown>): Command {
  return (state, dispatch) => {
    const on = state.selection.$from.parent.type === type && blockActive(state, type, attrs);
    return setBlockType(on ? nodes.paragraph : type, on ? undefined : attrs)(state, dispatch);
  };
}

export function toggleWrap(type: NodeType): Command {
  return (state, dispatch) => (ancestor(state, type) ? lift(state, dispatch) : wrapIn(type)(state, dispatch));
}

export function toggleList(type: NodeType): Command {
  return (state, dispatch) => {
    if (ancestor(state, type)) return liftListItem(nodes.list_item)(state, dispatch);
    return wrapInList(type)(state, dispatch);
  };
}

/** Makes the current list item a task, or a plain item again. */
export const toggleTask: Command = (state, dispatch) => {
  const item = ancestor(state, nodes.list_item);
  if (!item) {
    if (!wrapInList(nodes.bullet_list)(state)) return false;
    return wrapInList(nodes.bullet_list)(state, (tr) => {
      const made = tr.selection.$from;
      for (let d = made.depth; d > 0; d--) {
        if (made.node(d).type !== nodes.list_item) continue;
        tr.setNodeMarkup(made.before(d), undefined, { ...made.node(d).attrs, checked: false });
        break;
      }
      dispatch?.(tr);
    });
  }
  const checked = item.node.attrs.checked === null ? false : null;
  dispatch?.(state.tr.setNodeMarkup(item.pos, undefined, { ...item.node.attrs, checked }));
  return true;
};

/** Enter in a list. A new item in a task list is an unchecked task. */
export const splitItem: Command = (state, dispatch) => {
  const item = ancestor(state, nodes.list_item);
  if (!item) return false;
  const attrs = { checked: item.node.attrs.checked === null ? null : false, spread: item.node.attrs.spread };
  return splitListItem(nodes.list_item, attrs)(state, dispatch);
};

export const insertRule: Command = (state, dispatch) => {
  if (!dispatch) return true;
  const rule = nodes.horizontal_rule.create();
  const tr = state.tr.replaceSelectionWith(rule);
  tr.doc.descendants((node, pos) => {
    if (node === rule) afterRule(tr, pos);
    return node !== rule;
  });
  dispatch(tr.scrollIntoView());
  return true;
};

/**
 * Puts the cursor in the paragraph after a rule at pos, adding one if the
 * rule is the last thing there. A rule cannot hold the cursor, and typing
 * with it selected would replace it.
 */
export function afterRule(tr: Transaction, pos: number): void {
  const after = pos + 1;
  const next = tr.doc.resolve(after).nodeAfter;
  if (!next?.isTextblock) tr.insert(after, nodes.paragraph.create());
  tr.setSelection(TextSelection.create(tr.doc, after + 1));
}

export const insertBreak: Command = (state, dispatch) => {
  if (state.selection.$from.parent.type.spec.code) return false;
  dispatch?.(state.tr.replaceSelectionWith(nodes.hard_break.create()).scrollIntoView());
  return true;
};

/** Inserts a table of one header row and one body row. */
export const insertTable: Command = (state, dispatch) => {
  const cell = (type: NodeType, text: string) => type.create(null, text ? schema.text(text) : null);
  const table = nodes.table.create(null, [
    nodes.table_row.create(null, [cell(nodes.table_header, "Column"), cell(nodes.table_header, "Column")]),
    nodes.table_row.create(null, [cell(nodes.table_cell, ""), cell(nodes.table_cell, "")]),
  ]);
  if (!dispatch) return true;
  const tr = state.tr.replaceSelectionWith(table);
  // Leave the cursor in the first cell, wherever the table ended up.
  tr.doc.descendants((node, pos) => {
    if (node === table) tr.setSelection(TextSelection.create(tr.doc, pos + 3));
    return node !== table;
  });
  dispatch(tr.scrollIntoView());
  return true;
};

/** Typing ``` and Enter in a paragraph starts a code block. */
export const fenceToCode: Command = (state, dispatch) => {
  const { $from, empty } = state.selection;
  const match = /^```([\w+#.-]*)$/.exec($from.parent.textContent);
  if (!empty || $from.parent.type !== nodes.paragraph || !match) return false;
  if (!dispatch) return true;
  const tr = state.tr.delete($from.start(), $from.end());
  tr.setBlockType(tr.selection.from, tr.selection.from, nodes.code_block, { info: match[1] });
  dispatch(tr.scrollIntoView());
  return true;
};

/**
 * Sets, changes or removes a link on the selection. ask is given the current
 * target and returns the new one, "" to remove the link, or null to cancel.
 */
export function editLink(ask: (current: string) => string | null): Command {
  return (state, dispatch) => {
    const { from, to, empty, $from } = state.selection;
    const existing = marks.link.isInSet($from.marks()) ?? marks.link.isInSet(state.doc.resolve(to).marks());
    if (empty && !existing) return false;
    if (!dispatch) return true;
    const href = ask(existing?.attrs.href ?? "");
    if (href === null) return true;
    let [a, b] = [from, to];
    if (empty) [a, b] = markExtent(state, $from.pos, marks.link);
    const tr = state.tr.removeMark(a, b, marks.link);
    if (href !== "") tr.addMark(a, b, marks.link.create({ href }));
    dispatch(tr);
    return true;
  };
}

/** The range around pos over which a mark runs unbroken. */
function markExtent(state: EditorState, pos: number, type: MarkType): [number, number] {
  const $pos = state.doc.resolve(pos);
  const parent = $pos.parent;
  let from = $pos.start();
  let start = from;
  let end = from;
  let hit = false;
  parent.forEach((child, offset) => {
    const a = from + offset;
    const b = a + child.nodeSize;
    const has = !!type.isInSet(child.marks);
    if (has && !hit && a <= pos && pos <= b) {
      hit = true;
      [start, end] = [a, b];
    } else if (has && hit && a === end) end = b;
  });
  return hit ? [start, end] : [pos, pos];
}

/** Moves the cursor to the end of the document, into a paragraph. */
export const selectEnd: Command = (state, dispatch) => {
  dispatch?.(state.tr.setSelection(TextSelection.atEnd(state.doc)));
  return true;
};

export const toggles = {
  strong: toggleMark(marks.strong),
  em: toggleMark(marks.em),
  strike: toggleMark(marks.strike),
  code: toggleMark(marks.code),
};
