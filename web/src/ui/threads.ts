import type { Thread } from "./api";
import { renderDiff } from "./diffview";
import { clear, h, when } from "./dom";
import type { Segment } from "./api";

export interface ThreadActions {
  reply(id: number, body: string): Promise<unknown>;
  resolve(id: number, body: string): Promise<unknown>;
  reopen(id: number, body: string): Promise<unknown>;
  /** Submits the comment being written. */
  create(body: string): void;
  cancel(): void;
  select(id: number | null): void;
  changes(thread: Thread): Promise<Segment[]>;
}

const GAP = 10;

/**
 * The column of comment threads beside the document. Threads with a place in
 * the text sit level with it; outdated and resolved ones are listed below.
 */
export class ThreadPanel {
  readonly dom = h("aside", { class: "threads", "aria-label": "Comments" });
  private threads: Thread[] = [];
  private cards = new Map<number, HTMLElement>();
  private tops = new Map<number, number>();
  private drafts = new Map<number, string>();
  private active: number | null = null;
  private composer: HTMLElement | null = null;
  private composerTop = 0;
  private rest = h("div", { class: "threads-rest" });
  private showResolved = false;

  constructor(private actions: ThreadActions) {}

  /** Replaces the thread data. Text being typed into a card is kept. */
  set(threads: Thread[]): void {
    const focus = this.focused();
    this.threads = threads;
    this.render();
    if (focus) this.restoreFocus(focus);
  }

  /** Where each anchored thread's text is, in pixels from the top of the column. */
  place(tops: Map<number, number>): void {
    this.tops = tops;
    this.layout();
  }

  setActive(id: number | null): void {
    this.active = id;
    for (const [tid, card] of this.cards) card.classList.toggle("active", tid === id);
    this.layout();
  }

  /** Opens the box for a new comment at a vertical position. */
  compose(top: number): void {
    this.closeComposer();
    const input = h("textarea", { placeholder: "Comment…", rows: "3", "aria-label": "New comment" });
    const submit = () => {
      const body = input.value.trim();
      if (body) this.actions.create(body);
    };
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) submit();
      if (e.key === "Escape") this.actions.cancel();
    });
    const send = h("button", { type: "button", class: "primary", "data-action": "comment" }, "Comment");
    send.addEventListener("click", submit);
    const cancel = h("button", { type: "button", "data-action": "cancel" }, "Cancel");
    cancel.addEventListener("click", () => this.actions.cancel());
    this.composer = h("div", { class: "card composer" }, input, h("div", { class: "buttons" }, send, cancel));
    this.composerTop = top;
    this.dom.append(this.composer);
    this.layout();
    input.focus();
  }

  closeComposer(): void {
    this.composer?.remove();
    this.composer = null;
    this.layout();
  }

  private anchored(t: Thread): boolean {
    return t.status === "open" && !t.outdated && this.tops.has(t.id);
  }

  private render(): void {
    for (const card of this.cards.values()) card.remove();
    this.cards.clear();
    this.rest.remove();
    for (const t of this.threads) {
      const card = this.card(t);
      this.cards.set(t.id, card);
      if (t.status === "open" && !t.outdated) this.dom.append(card);
    }
    this.renderRest();
    this.layout();
  }

  private renderRest(): void {
    clear(this.rest);
    const outdated = this.threads.filter((t) => t.status === "open" && t.outdated);
    const resolved = this.threads.filter((t) => t.status === "resolved");
    if (outdated.length > 0) {
      this.rest.append(h("h3", {}, `Outdated (${outdated.length})`));
      this.rest.append(h("p", { class: "muted" }, "The text these were on has been deleted."));
      for (const t of outdated) this.rest.append(this.cards.get(t.id)!);
    }
    if (resolved.length > 0) {
      const toggle = h("button", { type: "button", class: "link", "data-action": "toggle-resolved" }, `${this.showResolved ? "Hide" : "Show"} resolved (${resolved.length})`);
      toggle.addEventListener("click", () => {
        this.showResolved = !this.showResolved;
        this.renderRest();
        this.layout();
      });
      this.rest.append(h("h3", {}, toggle));
      if (this.showResolved) for (const t of resolved) this.rest.append(this.cards.get(t.id)!);
    }
    this.dom.append(this.rest);
  }

  /** Stacks the anchored cards level with their text, pushing down any that would overlap. */
  private layout(): void {
    const placed: { top: number; el: HTMLElement; prefer: boolean }[] = [];
    for (const t of this.threads) {
      const card = this.cards.get(t.id)!;
      if (this.anchored(t)) {
        card.classList.add("anchored");
        placed.push({ top: this.tops.get(t.id)!, el: card, prefer: t.id === this.active });
      } else card.classList.remove("anchored");
    }
    if (this.composer) placed.push({ top: this.composerTop, el: this.composer, prefer: true });
    placed.sort((a, b) => a.top - b.top || Number(b.prefer) - Number(a.prefer));
    let floor = 0;
    for (const p of placed) {
      const top = Math.max(p.top, floor);
      p.el.style.top = `${top}px`;
      floor = top + p.el.offsetHeight + GAP;
    }
    this.rest.style.marginTop = `${floor + GAP}px`;
  }

  private card(t: Thread): HTMLElement {
    const card = h("div", { class: "card thread", "data-thread": String(t.id), "data-status": t.status });
    card.classList.toggle("active", t.id === this.active);
    card.classList.toggle("outdated", t.outdated);
    const quote = t.text || t.quote;
    card.append(h("blockquote", { class: "quote" }, quote.length > 140 ? quote.slice(0, 140) + "…" : quote));
    for (const m of t.messages) {
      card.append(
        h(
          "div",
          { class: `message ${m.author}` },
          h("div", { class: "meta" }, h("span", { class: "author" }, m.author === "agent" ? "Agent" : "You"), h("span", { class: "time" }, when(m.created_at))),
          h("div", { class: "body" }, m.body),
        ),
      );
    }
    if (t.status === "open" && !t.awaiting_agent) card.append(h("div", { class: "hint" }, "Waiting for your answer"));
    card.append(t.status === "open" ? this.openControls(t) : this.resolvedControls(t, card));
    card.addEventListener("mousedown", () => this.actions.select(t.id));
    return card;
  }

  private openControls(t: Thread): HTMLElement {
    const input = h("textarea", { placeholder: "Reply…", rows: "2", "aria-label": "Reply" });
    input.value = this.drafts.get(t.id) ?? "";
    input.addEventListener("input", () => {
      this.drafts.set(t.id, input.value);
      this.layout();
    });
    const done = () => this.drafts.delete(t.id);
    const reply = h("button", { type: "button", class: "primary", "data-action": "reply" }, "Reply");
    reply.addEventListener("click", () => {
      if (input.value.trim()) void this.actions.reply(t.id, input.value.trim()).then(done);
    });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) reply.click();
    });
    const resolve = h("button", { type: "button", "data-action": "resolve" }, "Resolve");
    resolve.addEventListener("click", () => void this.actions.resolve(t.id, input.value.trim()).then(done));
    return h("div", { class: "controls" }, input, h("div", { class: "buttons" }, reply, resolve));
  }

  private resolvedControls(t: Thread, card: HTMLElement): HTMLElement {
    const reopen = h("button", { type: "button", "data-action": "reopen" }, "Reopen");
    reopen.addEventListener("click", () => void this.actions.reopen(t.id, ""));
    const show = h("button", { type: "button", "data-action": "changes" }, "Show changes");
    show.addEventListener("click", async () => {
      const old = card.querySelector(".diff");
      if (old) return old.remove();
      card.append(renderDiff(await this.actions.changes(t)));
    });
    return h("div", { class: "buttons" }, show, reopen);
  }

  private focused(): { id: number; at: number } | null {
    const el = document.activeElement;
    if (!(el instanceof HTMLTextAreaElement)) return null;
    const card = el.closest<HTMLElement>(".thread");
    return card ? { id: Number(card.dataset.thread), at: el.selectionStart } : null;
  }

  private restoreFocus(f: { id: number; at: number }): void {
    const input = this.cards.get(f.id)?.querySelector("textarea");
    if (!input) return;
    input.focus();
    input.setSelectionRange(f.at, f.at);
  }
}
