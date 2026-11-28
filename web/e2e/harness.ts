import { test as base, expect, type Page } from "@playwright/test";
import { spawn, spawnSync, type ChildProcess } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const BINARY = resolve(dirname(fileURLToPath(import.meta.url)), "../../mdwizard");

/** A served directory and the server process over it. */
export class Served {
  url = "";
  private proc: ChildProcess | null = null;

  constructor(
    readonly dir: string,
    private args: string[] = [],
  ) {}

  /** Starts the server and waits for the URL it prints. */
  async start(): Promise<void> {
    const proc = spawn(BINARY, ["serve", this.dir, ...this.args], { stdio: ["ignore", "pipe", "pipe"] });
    this.proc = proc;
    this.url = await new Promise<string>((ok, fail) => {
      let out = "";
      let err = "";
      proc.stdout!.on("data", (chunk: Buffer) => {
        out += chunk.toString();
        const m = /URL:\s+(\S+)/.exec(out);
        if (m) ok(m[1]);
      });
      proc.stderr!.on("data", (chunk: Buffer) => (err += chunk.toString()));
      proc.on("exit", (code) => fail(new Error(`serve exited with ${code}: ${err}`)));
    });
  }

  private async end(signal: NodeJS.Signals): Promise<void> {
    const proc = this.proc;
    if (!proc || proc.exitCode !== null) return;
    this.proc = null;
    await new Promise<void>((done) => {
      proc.removeAllListeners("exit");
      proc.on("exit", () => done());
      proc.kill(signal);
    });
  }

  stop(): Promise<void> {
    return this.end("SIGTERM");
  }

  /** Stops the server with no chance to clean up. */
  kill(): Promise<void> {
    return this.end("SIGKILL");
  }

  write(name: string, content: string): void {
    const path = join(this.dir, name);
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, content);
  }

  read(name: string): string {
    return readFileSync(join(this.dir, name), "utf8");
  }

  remove(name: string): void {
    rmSync(join(this.dir, name), { recursive: true });
  }

  /** Runs the CLI against this directory, as the agent would. */
  cli(...args: string[]): { code: number; stdout: string; stderr: string } {
    const r = spawnSync(BINARY, [...args, "--dir", this.dir], { encoding: "utf8", timeout: 20_000 });
    return { code: r.status ?? -1, stdout: r.stdout, stderr: r.stderr };
  }

  /** The threads currently waiting for the agent. */
  waiting(): CLIThread[] {
    const r = this.cli("wait", "--timeout", "10s");
    expect(r.code, r.stderr).toBe(0);
    return JSON.parse(r.stdout).threads;
  }
}

export interface CLIThread {
  id: number;
  file: string;
  path: string;
  status: string;
  awaiting_agent: boolean;
  outdated: boolean;
  start_line: number;
  end_line: number;
  text: string;
  quote: string;
  messages: { author: string; body: string }[];
}

interface Fixtures {
  /** Starts a server over a new directory holding the given files. */
  serve(files: Record<string, string>, ...args: string[]): Promise<Served>;
}

export const test = base.extend<Fixtures>({
  serve: async ({}, use) => {
    const started: Served[] = [];
    await use(async (files, ...args) => {
      const served = new Served(mkdtempSync(join(tmpdir(), "mdwizard-e2e-")), args);
      for (const [name, content] of Object.entries(files)) served.write(name, content);
      await served.start();
      started.push(served);
      return served;
    });
    for (const s of started) {
      await s.stop();
      rmSync(s.dir, { recursive: true, force: true });
    }
  },
});

export { expect };

/** The editable document. */
export const doc = (page: Page) => page.locator(".document");

/** Opens the app and waits until a document is showing and saved. */
export async function open(page: Page, served: Served, path?: string): Promise<void> {
  await page.goto(served.url + (path ? `#/${path}` : ""));
  await expect(doc(page)).toBeVisible();
  await expect(page.locator(".status")).toHaveText("Saved");
}

/** Puts the cursor right after the first occurrence of text in the document. */
export async function cursorAfter(page: Page, text: string): Promise<void> {
  await select(page, text, true);
}

/** Selects the first occurrence of text in the document, as a drag would. */
export async function selectText(page: Page, text: string): Promise<void> {
  await select(page, text, false);
}

async function select(page: Page, text: string, collapse: boolean): Promise<void> {
  // Focus first: on focus the editor puts its own selection back.
  await doc(page).focus();
  await doc(page).evaluate(
    (root, [needle, collapse]) => {
      const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
      for (let node = walker.nextNode(); node; node = walker.nextNode()) {
        const at = node.textContent!.indexOf(needle as string);
        if (at < 0) continue;
        const range = document.createRange();
        range.setStart(node, collapse ? at + (needle as string).length : at);
        range.setEnd(node, at + (needle as string).length);
        const sel = window.getSelection()!;
        sel.removeAllRanges();
        sel.addRange(range);
        return;
      }
      throw new Error(`text not found: ${needle}`);
    },
    [text, collapse] as const,
  );
}

/** Waits for the file to have the given content. */
export async function expectFile(served: Served, name: string, content: string | RegExp): Promise<void> {
  const check = expect.poll(() => served.read(name), { timeout: 7_000 });
  await (typeof content === "string" ? check.toBe(content) : check.toMatch(content));
}

/** Starts a comment on text and submits it. */
export async function comment(page: Page, text: string, body: string): Promise<void> {
  await selectText(page, text);
  await page.locator(".comment-button").click();
  await page.locator(".composer textarea").fill(body);
  await page.locator('.composer [data-action="comment"]').click();
  await expect(page.locator(".thread", { hasText: body })).toBeVisible();
}
