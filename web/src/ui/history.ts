import { api, type Version } from "./api";
import { renderDiff } from "./diffview";
import { clear, h, when } from "./dom";

const who = (author: string) => (author === "agent" ? "Agent" : "You");

/**
 * The history of one document: its versions, and a diff between any two of
 * them. A version is compared with the one before it unless another is
 * chosen.
 */
export class HistoryPanel {
  readonly dom = h("section", { class: "history", hidden: true, "aria-label": "History" });
  private list = h("ol", { class: "versions" });
  private view = h("div", { class: "version-view" });
  private versions: Version[] = [];
  private selected: number | null = null;
  private base: number | null = null;
  private path = "";
  // Counts renders of the view, so one that was overtaken while it waited
  // for its diff does not add a second diff to the page.
  private renders = 0;

  constructor(
    private onClose: () => void,
    private onRestored: () => void,
  ) {
    const close = h("button", { type: "button", "data-action": "close-history" }, "Close");
    close.addEventListener("click", () => this.onClose());
    this.dom.append(h("header", {}, h("h2", {}, "History"), close), h("div", { class: "history-body" }, this.list, this.view));
  }

  get open(): boolean {
    return !this.dom.hidden;
  }

  async show(path: string): Promise<void> {
    this.path = path;
    this.dom.hidden = false;
    await this.reload();
  }

  hide(): void {
    this.dom.hidden = true;
  }

  /** Fetches the versions again, keeping the selection if it still exists. */
  async reload(): Promise<void> {
    if (!this.open) return;
    this.versions = await api.versions(this.path);
    if (!this.versions.some((v) => v.id === this.selected)) {
      this.selected = this.versions[this.versions.length - 1]?.id ?? null;
      this.base = null;
    }
    this.renderList();
    await this.renderView();
  }

  private renderList(): void {
    clear(this.list);
    for (const v of [...this.versions].reverse()) {
      const item = h(
        "button",
        { type: "button", class: v.id === this.selected ? "version current" : "version", "data-version": String(v.id) },
        h("span", { class: `author ${v.author}` }, who(v.author)),
        h("span", { class: "time" }, when(v.ended_at)),
      );
      item.addEventListener("click", () => {
        this.selected = v.id;
        this.base = null;
        this.renderList();
        void this.renderView();
      });
      this.list.append(h("li", {}, item));
    }
  }

  private previous(id: number): number | null {
    const i = this.versions.findIndex((v) => v.id === id);
    return i > 0 ? this.versions[i - 1].id : null;
  }

  private async renderView(): Promise<void> {
    const run = ++this.renders;
    clear(this.view);
    const v = this.versions.find((x) => x.id === this.selected);
    if (!v) return;
    const base = this.base ?? this.previous(v.id);
    const bar = h("div", { class: "version-bar" }, h("strong", {}, `${who(v.author)}, ${when(v.ended_at)}`), this.compare(v, base));
    const latest = this.versions[this.versions.length - 1].id === v.id;
    if (!latest) {
      const restore = h("button", { type: "button", class: "primary", "data-action": "restore" }, "Restore this version");
      restore.addEventListener("click", async () => {
        await api.restore(v.id);
        this.onRestored();
        await this.reload();
      });
      bar.append(restore);
    }
    this.view.append(bar);
    if (base === null) {
      this.view.append(h("p", { class: "muted" }, "This is the first version; there is nothing earlier to compare it with."));
      return;
    }
    const [from, to] = base < v.id ? [base, v.id] : [v.id, base];
    const segments = await api.diff(from, to);
    if (run === this.renders) this.view.append(renderDiff(segments));
  }

  /** The control that picks which other version to compare with. */
  private compare(v: Version, base: number | null): HTMLElement {
    const select = h("select", { "aria-label": "Compare with" });
    for (const other of [...this.versions].reverse()) {
      if (other.id === v.id) continue;
      const label = `${who(other.author)}, ${when(other.ended_at)}` + (other.id === this.previous(v.id) ? " (previous)" : "");
      const option = h("option", { value: String(other.id) }, label);
      option.selected = other.id === base;
      select.append(option);
    }
    select.addEventListener("change", () => {
      this.base = Number(select.value);
      void this.renderView();
    });
    return h("label", { class: "compare" }, "Compared with ", select);
  }
}
