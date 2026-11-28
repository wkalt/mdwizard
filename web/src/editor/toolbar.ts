import { redo, undo } from "prosemirror-history";
import type { Command, EditorState } from "prosemirror-state";
import { addColumnAfter, addRowAfter, deleteColumn, deleteRow, deleteTable } from "prosemirror-tables";
import type { EditorView } from "prosemirror-view";
import { schema } from "../markdown/schema";
import { h } from "../ui/dom";
import {
  ancestor,
  blockActive,
  editLink,
  insertRule,
  insertTable,
  markActive,
  toggleBlock,
  toggleList,
  toggles,
  toggleTask,
  toggleWrap,
} from "./commands";

const { nodes, marks } = schema;

interface Button {
  id: string;
  label: string;
  title: string;
  command: Command;
  active?: (state: EditorState) => boolean;
  /** Only shown while this holds. */
  when?: (state: EditorState) => boolean;
}

const inTable = (state: EditorState) => !!ancestor(state, nodes.table);
const isTask = (state: EditorState) => ancestor(state, nodes.list_item)?.node.attrs.checked != null;

function buttons(askLink: (current: string) => string | null): (Button | "|")[] {
  const heading = (level: number): Button => ({
    id: `h${level}`,
    label: `H${level}`,
    title: `Heading ${level}`,
    command: toggleBlock(nodes.heading, { level }),
    active: (s) => blockActive(s, nodes.heading, { level }),
  });
  return [
    { id: "undo", label: "↶", title: "Undo", command: undo },
    { id: "redo", label: "↷", title: "Redo", command: redo },
    "|",
    { id: "strong", label: "B", title: "Bold", command: toggles.strong, active: (s) => markActive(s, marks.strong) },
    { id: "em", label: "I", title: "Italic", command: toggles.em, active: (s) => markActive(s, marks.em) },
    { id: "strike", label: "S", title: "Strikethrough", command: toggles.strike, active: (s) => markActive(s, marks.strike) },
    { id: "code", label: "</>", title: "Inline code", command: toggles.code, active: (s) => markActive(s, marks.code) },
    { id: "link", label: "Link", title: "Link", command: editLink(askLink), active: (s) => markActive(s, marks.link) },
    "|",
    heading(1),
    heading(2),
    heading(3),
    "|",
    { id: "bullet", label: "• List", title: "Bullet list", command: toggleList(nodes.bullet_list), active: (s) => !!ancestor(s, nodes.bullet_list) && !isTask(s) },
    { id: "ordered", label: "1. List", title: "Numbered list", command: toggleList(nodes.ordered_list), active: (s) => !!ancestor(s, nodes.ordered_list) },
    { id: "task", label: "☑ Task", title: "Task list", command: toggleTask, active: isTask },
    { id: "quote", label: "❝ Quote", title: "Quote", command: toggleWrap(nodes.blockquote), active: (s) => !!ancestor(s, nodes.blockquote) },
    { id: "codeblock", label: "Code", title: "Code block", command: toggleBlock(nodes.code_block), active: (s) => blockActive(s, nodes.code_block) },
    { id: "rule", label: "―", title: "Horizontal rule", command: insertRule },
    { id: "table", label: "Table", title: "Insert table", command: insertTable, when: (s) => !inTable(s) },
    { id: "row", label: "+ Row", title: "Add a row below", command: addRowAfter, when: inTable },
    { id: "column", label: "+ Column", title: "Add a column to the right", command: addColumnAfter, when: inTable },
    { id: "delrow", label: "− Row", title: "Delete this row", command: deleteRow, when: inTable },
    { id: "delcolumn", label: "− Column", title: "Delete this column", command: deleteColumn, when: inTable },
    { id: "deltable", label: "✕ Table", title: "Delete the table", command: deleteTable, when: inTable },
  ];
}

/** The formatting toolbar. update() is called whenever the editor changes. */
export class Toolbar {
  readonly dom: HTMLElement;
  private view: EditorView | null = null;
  private items: { button: Button; el: HTMLButtonElement }[] = [];

  constructor(askLink: (current: string) => string | null) {
    this.dom = h("div", { class: "toolbar", role: "toolbar" });
    for (const b of buttons(askLink)) {
      if (b === "|") {
        this.dom.append(h("span", { class: "sep" }));
        continue;
      }
      const el = h("button", { type: "button", title: b.title, "data-cmd": b.id }, b.label);
      // mousedown, not click: a click would take focus from the editor
      // and lose the selection the command is meant to act on.
      el.addEventListener("mousedown", (e) => {
        e.preventDefault();
        if (!this.view) return;
        b.command(this.view.state, this.view.dispatch, this.view);
        this.view.focus();
      });
      this.items.push({ button: b, el });
      this.dom.append(el);
    }
  }

  attach(view: EditorView | null): void {
    this.view = view;
    this.update();
  }

  update(): void {
    const state = this.view?.state;
    for (const { button, el } of this.items) {
      el.hidden = !state || (button.when ? !button.when(state) : false);
      el.disabled = !state || !button.command(state);
      el.classList.toggle("active", !!state && !!button.active?.(state));
    }
  }
}
