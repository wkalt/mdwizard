import type { ID } from "../crdt/doc";

export interface FileEntry {
  path: string;
  open_threads: number;
}

export interface Message {
  id: number;
  author: string;
  body: string;
  created_at: number;
}

export interface Thread {
  id: number;
  file: string;
  status: "open" | "resolved";
  outdated: boolean;
  awaiting_agent: boolean;
  quote: string;
  text: string;
  start: ID;
  end: ID;
  created_at: number;
  resolved_at: number | null;
  created_version: number;
  resolved_version: number | null;
  messages: Message[];
}

export interface Version {
  id: number;
  author: string;
  started_at: number;
  ended_at: number;
}

export interface Segment {
  op: "=" | "-" | "+";
  text: string;
}

/** Thrown when the server refuses the cookie: the page was not opened from the printed URL. */
export class Unauthorized extends Error {}

async function call<T>(method: string, url: string, body?: unknown): Promise<T> {
  const res = await fetch(url, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.status === 401) throw new Unauthorized();
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error ?? `request failed (${res.status})`);
  return data as T;
}

const q = encodeURIComponent;

export const api = {
  tree: () => call<{ root: string; files: FileEntry[] }>("GET", "/api/tree"),
  threads: (path: string) => call<{ threads: Thread[] }>("GET", `/api/threads?all=1&path=${q(path)}`).then((r) => r.threads),
  reply: (id: number, body: string) => call<Thread>("POST", `/api/threads/${id}/reply`, { body }),
  resolve: (id: number, body: string) => call<Thread>("POST", `/api/threads/${id}/resolve`, { body }),
  reopen: (id: number, body: string) => call<Thread>("POST", `/api/threads/${id}/reopen`, { body }),
  versions: (path: string) => call<{ versions: Version[] }>("GET", `/api/versions?path=${q(path)}`).then((r) => r.versions),
  diff: (a: number, b: number) => call<{ segments: Segment[] }>("GET", `/api/diff?a=${a}&b=${b}`).then((r) => r.segments),
  restore: (id: number) => call<{ ok: boolean }>("POST", `/api/versions/${id}/restore`),
};
