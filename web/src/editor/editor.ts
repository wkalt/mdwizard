import { gapCursor } from "prosemirror-gapcursor";
import { history } from "prosemirror-history";
import { keymap } from "prosemirror-keymap";
import { Fragment, Slice, type Node as PMNode } from "prosemirror-model";
import { EditorState, type Transaction } from "prosemirror-state";
import { tableEditing } from "prosemirror-tables";
import { EditorView } from "prosemirror-view";
import type { TextEdit } from "../diff/text";
import { parseBlocks } from "../markdown/parse";
import { schema } from "../markdown/schema";
import { serialize } from "../markdown/serialize";
import { toPM } from "../markdown/topm";
import { DocModel } from "../model/model";
import { highlight } from "./highlight";
import { keys } from "./keys";
import { marksKey, marksPlugin, type Highlight } from "./marks";
import { replaceDoc } from "./replace";
import { rules } from "./rules";
import { imageView, ItemView } from "./views";

export interface EditorOptions {
  /** Path of the document, for resolving relative images. */
  path: string;
  /** The user changed the document; these edits bring the source in line. */
  onEdit(edits: TextEdit[]): void;
  /** Something that moves or resizes text happened: a change or a selection. */
  onUpdate(): void;
  /** The user followed a link. */
  onLink(href: string): void;
  askLink(current: string): string | null;
}

// Marks a transaction that brings the editor in line with the source, as
// opposed to one the user made. It is not turned into edits.
const SYNC = "mdwizard-sync";

const VERIFY_DELAY = 700;
const FLASH_MS = 1600;

/** The ProseMirror editor for one document, tied to its markdown source. */
export class Editor {
  readonly view: EditorView;
  readonly model: DocModel;
  private verifyTimer: number | undefined;
  private flashTimer: number | undefined;
  // Source that arrived while the user was mid-composition (an IME).
  private held: string | null = null;

  constructor(
    mount: HTMLElement,
    source: string,
    private options: EditorOptions,
  ) {
    this.model = new DocModel(source);
    this.view = new EditorView(mount, {
      state: EditorState.create({
        doc: this.model.doc,
        plugins: [rules(), keymap(keys(options.askLink)), history(), gapCursor(), tableEditing(), highlight(), marksPlugin()],
      }),
      nodeViews: {
        list_item: (node, view, getPos) => new ItemView(node, view, getPos),
        image: imageView(options.path),
      },
      dispatchTransaction: (tr) => this.dispatch(tr),
      handleClick: (_view, _pos, event) => this.click(event),
      clipboardTextSerializer: (slice) => sliceToMarkdown(slice),
      clipboardTextParser: (text, $context) => markdownToSlice(text, $context.parent.inlineContent),
      handleDOMEvents: {
        compositionend: () => {
          queueMicrotask(() => this.release());
          return false;
        },
      },
      attributes: { class: "document", spellcheck: "true" },
    });
  }

  private dispatch(tr: Transaction): void {
    const state = this.view.state.apply(tr);
    this.view.updateState(state);
    if (tr.docChanged && !tr.getMeta(SYNC)) {
      const edits = this.model.update(state.doc);
      if (edits.length > 0) this.options.onEdit(edits);
      this.scheduleVerify();
    }
    if (tr.docChanged || tr.selectionSet) this.options.onUpdate();
  }

  /** Brings the editor to a document the model has worked out. */
  private sync(next: PMNode, flash: boolean): void {
    const tr = this.view.state.tr;
    const changed = replaceDoc(tr, next);
    if (!tr.docChanged) {
      this.model.adopt(this.view.state.doc);
      return;
    }
    tr.setMeta(SYNC, true).setMeta("addToHistory", false);
    if (flash) tr.setMeta(marksKey, { flash: changed });
    this.view.dispatch(tr);
    this.model.adopt(this.view.state.doc);
    if (flash) this.fade();
  }

  private fade(): void {
    clearTimeout(this.flashTimer);
    this.flashTimer = window.setTimeout(() => {
      this.view.dispatch(this.view.state.tr.setMeta(marksKey, { flash: null }));
    }, FLASH_MS);
  }

  /**
   * The source changed somewhere else. While the user is composing a
   * character the editor's DOM must not be touched, so the change waits.
   */
  setSource(source: string): void {
    if (this.view.composing) {
      this.held = source;
      return;
    }
    const next = this.model.remote(source);
    if (next) this.sync(next, true);
  }

  private release(): void {
    if (this.held === null || this.view.composing) return;
    const source = this.held;
    this.held = null;
    this.setSource(source);
  }

  /**
   * After a pause in typing, checks that the editor still shows what the
   * source says, and corrects it if not. The block with the cursor is left
   * alone until the cursor moves on.
   */
  private scheduleVerify(): void {
    clearTimeout(this.verifyTimer);
    this.verifyTimer = window.setTimeout(() => {
      if (this.view.composing) return this.scheduleVerify();
      const cursor = this.view.hasFocus() ? this.model.blockAt(this.view.state.selection.from) : -1;
      const next = this.model.verify(cursor);
      if (next) this.sync(next, false);
    }, VERIFY_DELAY);
  }

  private click(event: MouseEvent): boolean {
    const link = (event.target as HTMLElement).closest?.("a[data-href]") as HTMLElement | null;
    if (!link || !(event.ctrlKey || event.metaKey)) return false;
    this.options.onLink(link.dataset.href!);
    return true;
  }

  /** The source range of the selection, or null if nothing is selected. */
  selectedSource(): [number, number] | null {
    const { from, to, empty } = this.view.state.selection;
    if (empty) return null;
    const lo = this.model.toSource(from, 1);
    const hi = this.model.toSource(to, -1);
    return hi > lo ? [lo, hi] : null;
  }

  setHighlights(list: Highlight[]): void {
    this.view.dispatch(this.view.state.tr.setMeta(marksKey, { threads: list }));
  }

  destroy(): void {
    clearTimeout(this.verifyTimer);
    clearTimeout(this.flashTimer);
    this.view.destroy();
  }
}

/** Copying gives markdown, so text pasted elsewhere keeps its structure. */
function sliceToMarkdown(slice: Slice): string {
  const parts: string[] = [];
  slice.content.forEach((node) => {
    if (node.isBlock) parts.push(serialize(node));
    else parts.push(serialize(schema.nodes.paragraph.create(null, node)));
  });
  return slice.content.firstChild?.isBlock ? parts.join("\n\n") : parts.join("");
}

/** Pasting plain text reads it as markdown. */
function markdownToSlice(text: string, inline: boolean): Slice {
  const nodes = parseBlocks(text).blocks.map((b) => toPM(b.node, b.src, b.start).node);
  if (nodes.length === 0) return Slice.empty;
  // One paragraph pasted into a line of text joins that line.
  if (nodes.length === 1 && nodes[0].type === schema.nodes.paragraph && inline) return new Slice(nodes[0].content, 0, 0);
  return Slice.maxOpen(Fragment.from(nodes));
}
