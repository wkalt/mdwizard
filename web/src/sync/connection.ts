/** Something the server sent. Fields depend on t; see internal/hub/events.go. */
export interface ServerEvent {
  t: string;
  path?: string;
  seq?: number;
  state?: unknown[];
  batches?: { seq: number; ops: unknown[] }[];
  batch?: { seq: number; ops: unknown[]; author: string; origin?: string; id?: number };
  error?: string;
}

interface Handlers {
  onMessage(ev: ServerEvent): void;
  /** Called on every connect, including reconnects. */
  onOpen(): void;
  onClose(): void;
}

const FIRST_RETRY = 250;
const MAX_RETRY = 4000;

/**
 * The WebSocket to the server. It reconnects by itself, backing off, for as
 * long as the page is open; what to resend after a reconnect is up to the
 * caller, in onOpen.
 */
export class Connection {
  private socket: WebSocket | null = null;
  private retry = FIRST_RETRY;
  private closed = false;

  constructor(
    readonly client: string,
    private handlers: Handlers,
  ) {
    this.connect();
  }

  get open(): boolean {
    return this.socket?.readyState === WebSocket.OPEN;
  }

  private connect(): void {
    const scheme = location.protocol === "https:" ? "wss" : "ws";
    const socket = new WebSocket(`${scheme}://${location.host}/api/ws?client=${this.client}`);
    this.socket = socket;
    socket.onopen = () => {
      this.retry = FIRST_RETRY;
      this.handlers.onOpen();
    };
    socket.onmessage = (e) => this.handlers.onMessage(JSON.parse(e.data as string));
    socket.onclose = () => {
      if (this.socket !== socket) return;
      this.socket = null;
      this.handlers.onClose();
      if (this.closed) return;
      setTimeout(() => this.connect(), this.retry);
      this.retry = Math.min(MAX_RETRY, this.retry * 2);
    };
  }

  /** Sends a message; false if there is no connection to send it on. */
  send(msg: unknown): boolean {
    if (!this.open) return false;
    this.socket!.send(JSON.stringify(msg));
    return true;
  }

  close(): void {
    this.closed = true;
    this.socket?.close();
  }
}

/** A random CRDT client ID: lowercase ASCII, as the server requires. */
export function newClientID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(10));
  return Array.from(bytes, (b) => "abcdefghijklmnopqrstuvwxyz0123456789"[b % 36]).join("");
}
