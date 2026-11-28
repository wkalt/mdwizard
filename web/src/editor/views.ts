import type { Node as PMNode } from "prosemirror-model";
import type { EditorView, NodeView } from "prosemirror-view";
import { imageURL } from "../markdown/schema";

/**
 * A list item. A task item gets a checkbox the user can click; the checkbox
 * is not part of the editable content.
 */
export class ItemView implements NodeView {
  dom: HTMLElement;
  contentDOM: HTMLElement;
  private box: HTMLInputElement | null = null;

  constructor(
    private node: PMNode,
    private view: EditorView,
    private getPos: () => number | undefined,
  ) {
    this.dom = document.createElement("li");
    this.contentDOM = document.createElement("div");
    this.contentDOM.className = "item-body";
    this.render();
    this.dom.append(this.contentDOM);
  }

  private render(): void {
    const checked = this.node.attrs.checked as boolean | null;
    this.dom.classList.toggle("task", checked !== null);
    if (checked === null) {
      this.box?.remove();
      this.box = null;
      return;
    }
    if (!this.box) {
      this.box = document.createElement("input");
      this.box.type = "checkbox";
      this.box.contentEditable = "false";
      this.box.addEventListener("mousedown", (e) => e.preventDefault());
      this.box.addEventListener("click", (e) => this.toggle(e));
      this.dom.prepend(this.box);
    }
    this.box.checked = checked;
  }

  private toggle(e: Event): void {
    e.preventDefault();
    const pos = this.getPos();
    if (pos === undefined) return;
    const attrs = { ...this.node.attrs, checked: !this.node.attrs.checked };
    this.view.dispatch(this.view.state.tr.setNodeMarkup(pos, undefined, attrs));
  }

  update(node: PMNode): boolean {
    if (node.type !== this.node.type) return false;
    this.node = node;
    this.render();
    return true;
  }

  stopEvent(e: Event): boolean {
    return e.target === this.box;
  }

  ignoreMutation(m: MutationRecord | { type: "selection"; target: Node }): boolean {
    return m.target === this.box || m.target === this.dom;
  }
}

/**
 * An image. Paths are resolved against the document and loaded through the
 * server. Images on other hosts are not fetched: this is a local tool, and
 * the page makes no request to anywhere else. They show as their alt text.
 */
export function imageView(path: string) {
  return (node: PMNode): NodeView => {
    const url = imageURL(node.attrs.src, path);
    if (!url) {
      const span = document.createElement("span");
      span.className = "image-remote";
      span.textContent = node.attrs.alt || node.attrs.src;
      span.title = `Remote image, not loaded: ${node.attrs.src}`;
      return { dom: span };
    }
    const img = document.createElement("img");
    img.src = url;
    img.alt = node.attrs.alt;
    if (node.attrs.title) img.title = node.attrs.title;
    return { dom: img };
  };
}
