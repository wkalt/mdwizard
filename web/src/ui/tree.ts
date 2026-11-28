import type { FileEntry } from "./api";
import { clear, h } from "./dom";

interface Dir {
  dirs: Map<string, Dir>;
  files: FileEntry[];
}

function nest(files: FileEntry[]): Dir {
  const root: Dir = { dirs: new Map(), files: [] };
  for (const f of files) {
    const parts = f.path.split("/");
    let dir = root;
    for (const part of parts.slice(0, -1)) {
      if (!dir.dirs.has(part)) dir.dirs.set(part, { dirs: new Map(), files: [] });
      dir = dir.dirs.get(part)!;
    }
    dir.files.push(f);
  }
  return root;
}

/** The list of markdown files, as a tree of folders. */
export class Tree {
  readonly dom = h("nav", { class: "tree", "aria-label": "Files" });
  private files: FileEntry[] = [];
  private current = "";

  constructor(private onOpen: (path: string) => void) {}

  set(root: string, files: FileEntry[]): void {
    this.files = files;
    this.dom.dataset.root = root;
    this.render();
  }

  select(path: string): void {
    this.current = path;
    this.render();
  }

  private render(): void {
    clear(this.dom);
    this.dom.append(h("div", { class: "tree-root" }, this.dom.dataset.root ?? ""));
    if (this.files.length === 0) this.dom.append(h("p", { class: "muted" }, "No markdown files here yet."));
    this.dom.append(this.list(nest(this.files)));
  }

  private list(dir: Dir): HTMLElement {
    const ul = h("ul");
    for (const [name, sub] of [...dir.dirs].sort(([a], [b]) => a.localeCompare(b))) {
      ul.append(h("li", { class: "dir" }, h("span", { class: "dir-name" }, name), this.list(sub)));
    }
    for (const f of dir.files) ul.append(this.file(f));
    return ul;
  }

  private file(f: FileEntry): HTMLElement {
    const name = f.path.split("/").pop()!;
    const link = h("a", { href: "#/" + f.path, class: f.path === this.current ? "file current" : "file", "data-path": f.path }, name);
    if (f.open_threads > 0) {
      link.append(h("span", { class: "count", title: `${f.open_threads} open` }, String(f.open_threads)));
    }
    link.addEventListener("click", (e) => {
      e.preventDefault();
      this.onOpen(f.path);
    });
    return h("li", {}, link);
  }
}
