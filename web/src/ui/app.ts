import { Editor } from "../editor/editor";
import type { Highlight } from "../editor/marks";
import { Toolbar } from "../editor/toolbar";
import type { ID } from "../crdt/doc";
import { Connection, newClientID, type ServerEvent } from "../sync/connection";
import { DocSync } from "../sync/docsync";
import { api, Unauthorized, type Thread } from "./api";
import { clear, h } from "./dom";
import { HistoryPanel } from "./history";
import { ThreadPanel } from "./threads";
import { Tree } from "./tree";

const MARKDOWN = /\.(md|markdown)$/i;

/** The page: file tree, the open document, its threads and its history. */
export class App {
  private conn!: Connection;
  private tree = new Tree((path) => this.navigate(path));
  private toolbar = new Toolbar((current) => window.prompt("Link address (empty to remove):", current));
  private panel: ThreadPanel;
  private history: HistoryPanel;
  private status = h("span", { class: "status", role: "status" });
  private title = h("span", { class: "doc-title" });
  private host = h("div", { class: "doc-host" });
  private notice = h("div", { class: "notice", hidden: true });
  private commentButton = h("button", { type: "button", class: "comment-button", hidden: true, title: "Comment on the selection" }, "+ Comment");

  private files = new Set<string>();
  private path = "";
  private sync: DocSync | null = null;
  private editor: Editor | null = null;
  private threads: Thread[] = [];
  private active: number | null = null;
  private draft: { start: ID; end: ID } | null = null;
  private frame = 0;
  private historyTimer: number | undefined;

  constructor(private root: HTMLElement) {
    this.panel = new ThreadPanel({
      reply: (id, body) => api.reply(id, body),
      resolve: (id, body) => api.resolve(id, body),
      reopen: (id, body) => api.reopen(id, body),
      create: (body) => this.createThread(body),
      cancel: () => this.cancelDraft(),
      select: (id) => this.setActive(id),
      changes: (t) => api.diff(t.created_version, t.resolved_version!),
    });
    this.history = new HistoryPanel(
      () => this.history.hide(),
      () => void this.refreshThreads(),
    );
  }

  async start(): Promise<void> {
    this.layout();
    try {
      await this.refreshTree();
    } catch (err) {
      if (err instanceof Unauthorized) return this.locked();
      throw err;
    }
    this.conn = new Connection(newClientID(), {
      onOpen: () => this.connected(),
      onClose: () => this.showStatus(),
      onMessage: (ev) => this.receive(ev),
    });
    window.addEventListener("hashchange", () => this.open(this.pathFromHash()));
    window.addEventListener("resize", () => this.changed());
    this.open(this.pathFromHash());
  }

  private layout(): void {
    const historyButton = h("button", { type: "button", "data-action": "history" }, "History");
    historyButton.addEventListener("click", () => {
      if (this.history.open) this.history.hide();
      else if (this.path) void this.history.show(this.path);
    });
    this.commentButton.addEventListener("mousedown", (e) => {
      e.preventDefault();
      this.startDraft();
    });
    this.panel.dom.append(this.commentButton);
    this.root.append(
      h("aside", { class: "sidebar" }, h("div", { class: "brand" }, "mdwizard"), this.tree.dom),
      h(
        "section",
        { class: "main" },
        h("header", { class: "topbar" }, this.toolbar.dom, h("span", { class: "spacer" }), this.title, this.status, historyButton),
        this.notice,
        h("div", { class: "scroll" }, h("div", { class: "page" }, this.host, this.panel.dom)),
        this.history.dom,
      ),
    );
  }

  private locked(): void {
    clear(this.root);
    this.root.append(
      h("div", { class: "locked" }, h("h1", {}, "mdwizard"), h("p", {}, "Open the URL printed by “mdwizard serve”, or run “mdwizard url” to see it again.")),
    );
  }

  private pathFromHash(): string {
    const path = decodeURIComponent(location.hash.replace(/^#\/?/, ""));
    if (path && this.files.has(path)) return path;
    return [...this.files].sort()[0] ?? "";
  }

  private navigate(path: string): void {
    if (location.hash === "#/" + path) this.open(path);
    else location.hash = "#/" + path;
  }

  private async refreshTree(): Promise<void> {
    const { root, files } = await api.tree();
    this.files = new Set(files.map((f) => f.path));
    this.tree.set(root, files);
    if (!this.path && files.length > 0 && this.conn) this.open(this.pathFromHash());
  }

  private connected(): void {
    this.showStatus();
    this.sync?.open();
    void this.refreshTree();
    if (this.path) void this.refreshThreads();
  }

  private receive(ev: ServerEvent): void {
    switch (ev.t) {
      case "tree":
        void this.refreshTree();
        return;
      case "threads":
        void this.refreshTree();
        if (ev.path === this.path) void this.refreshThreads();
        return;
      case "gone":
        if (ev.path === this.path) this.gone();
        return;
      case "error":
        console.warn("mdwizard:", ev.error);
        return;
    }
    this.sync?.receive(ev);
  }

  /** Switches to a document, discarding the editor of the one before. */
  private open(path: string): void {
    if (path === this.path && this.sync) return;
    this.close();
    this.path = path;
    this.tree.select(path);
    this.title.textContent = path;
    document.title = path ? `${path.split("/").pop()} — mdwizard` : "mdwizard";
    if (!path) return;
    this.sync = new DocSync(this.conn, path, {
      onLoad: (text) => this.mount(text),
      onRemote: (text) => {
        this.editor?.setSource(text);
        this.changed();
      },
      onStatus: () => this.showStatus(),
    });
    if (this.conn.open) this.sync.open();
  }

  private close(): void {
    this.sync?.leave();
    this.editor?.destroy();
    this.toolbar.attach(null);
    this.sync = null;
    this.editor = null;
    this.threads = [];
    this.active = null;
    this.draft = null;
    this.panel.closeComposer();
    this.panel.set([]);
    this.history.hide();
    this.notice.hidden = true;
    this.commentButton.hidden = true;
    clear(this.host);
  }

  private mount(text: string): void {
    this.editor = new Editor(this.host, text, {
      path: this.path,
      onEdit: (edits) => this.sync?.local(edits),
      onUpdate: () => this.changed(),
      onLink: (href) => this.follow(href),
      askLink: (current) => window.prompt("Link address (empty to remove):", current),
    });
    this.toolbar.attach(this.editor.view);
    this.showStatus();
    void this.refreshThreads();
  }

  private gone(): void {
    this.notice.textContent = "This file has been deleted or moved.";
    this.notice.hidden = false;
    this.editor?.view.setProps({ editable: () => false });
  }

  /** Follows a link: another document opens here, anything else in a new tab. */
  private follow(href: string): void {
    if (/^[a-z][a-z0-9+.-]*:/i.test(href)) {
      if (/^(https?|mailto):/i.test(href)) window.open(href, "_blank", "noopener,noreferrer");
      return;
    }
    const target = href.split(/[?#]/)[0];
    if (!MARKDOWN.test(target)) return;
    const parts = target.startsWith("/") ? [] : this.path.split("/").slice(0, -1);
    for (const part of decodeURIComponent(target).split("/")) {
      if (part === "..") parts.pop();
      else if (part !== "." && part !== "") parts.push(part);
    }
    const path = parts.join("/");
    if (this.files.has(path)) this.navigate(path);
  }

  private showStatus(): void {
    const online = this.conn?.open;
    const saved = this.sync?.saved ?? true;
    this.status.dataset.state = !online ? "offline" : saved ? "saved" : "saving";
    this.status.textContent = !online ? "Offline — edits are kept and will sync" : saved ? "Saved" : "Saving…";
  }

  private async refreshThreads(): Promise<void> {
    const path = this.path;
    const threads = await api.threads(path);
    if (path !== this.path) return;
    this.threads = threads;
    if (!threads.some((t) => t.id === this.active)) this.active = null;
    this.panel.set(threads);
    this.changed();
  }

  /** Something moved. Highlights and card positions are redone on the next frame. */
  private changed(): void {
    cancelAnimationFrame(this.frame);
    this.frame = requestAnimationFrame(() => this.place());
    if (this.history.open) {
      clearTimeout(this.historyTimer);
      this.historyTimer = window.setTimeout(() => void this.history.reload(), 1500);
    }
  }

  private place(): void {
    const editor = this.editor;
    if (!editor || !this.sync) return;
    this.toolbar.update();
    const origin = this.panel.dom.getBoundingClientRect().top;
    const highlights: Highlight[] = [];
    const tops = new Map<number, number>();
    for (const t of this.threads) {
      if (t.status !== "open" || t.outdated) continue;
      const range = this.sync.range(t.start, t.end);
      const ranges = range ? editor.model.toEditor(range[0], range[1]) : [];
      highlights.push({ id: t.id, ranges, active: t.id === this.active });
      if (ranges.length > 0) tops.set(t.id, editor.view.coordsAtPos(ranges[0][0]).top - origin);
    }
    editor.setHighlights(highlights);
    this.panel.place(tops);
    this.placeCommentButton(origin);
    this.followCursor(highlights);
  }

  private placeCommentButton(origin: number): void {
    const editor = this.editor!;
    const selected = editor.view.hasFocus() && editor.selectedSource() !== null && !this.draft;
    this.commentButton.hidden = !selected;
    if (selected) this.commentButton.style.top = `${editor.view.coordsAtPos(editor.view.state.selection.from).top - origin}px`;
  }

  /** Putting the cursor in commented text selects its thread. */
  private followCursor(highlights: Highlight[]): void {
    const editor = this.editor!;
    if (!editor.view.hasFocus()) return;
    const at = editor.view.state.selection.head;
    const hit = highlights.find((x) => x.ranges.some(([a, b]) => at >= a && at <= b));
    if ((hit?.id ?? null) !== this.active) this.setActive(hit?.id ?? null);
  }

  private setActive(id: number | null): void {
    if (id === this.active) return;
    this.active = id;
    this.panel.setActive(id);
    this.changed();
  }

  private startDraft(): void {
    const range = this.editor?.selectedSource();
    const anchor = range && this.sync?.anchor(range[0], range[1]);
    if (!anchor || !this.editor) return;
    this.draft = anchor;
    const origin = this.panel.dom.getBoundingClientRect().top;
    this.commentButton.hidden = true;
    this.panel.compose(this.editor.view.coordsAtPos(this.editor.view.state.selection.from).top - origin);
  }

  private cancelDraft(): void {
    this.draft = null;
    this.panel.closeComposer();
    this.editor?.view.focus();
  }

  private createThread(body: string): void {
    if (!this.draft) return;
    const sent = this.conn.send({ t: "comment", path: this.path, start: this.draft.start, end: this.draft.end, body });
    if (!sent) {
      window.alert("Not connected to mdwizard. The comment was not sent; try again in a moment.");
      return;
    }
    this.draft = null;
    this.panel.closeComposer();
  }
}
