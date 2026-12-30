/** What the application and the server say to each other, whether that is a worker thread or a program. */

/** Names and values, in their order. A name can be there several times. */
export type Headers = [name: string, value: string][];

export interface WorkerData {
  /** Variables of the server. */
  settings: [name: string, value: string][];
  /** Authorities for TLS, as PEM. */
  certificates: string;
  /** For the runtime of Go, which reads them before anything else. */
  runtime: Record<string, string>;
}

export type ToWorker =
  /** `body` is what an application has read already, `true` if it comes in parts, and `null` if there is none. */
  | {
      type: "request";
      id: number;
      method: string;
      url: string;
      headers: Headers;
      body: Uint8Array<ArrayBuffer> | boolean;
    }
  /** The next part of a body, after `more`. `null` is the end. */
  | { type: "body"; id: number; bytes: Uint8Array<ArrayBuffer> | null }
  /** The client took this many bytes. */
  | { type: "taken"; id: number; size: number }
  | { type: "cancel"; id: number }
  /** Asks for `settled`. */
  | { type: "settle"; id: number }
  | { type: "stop" };

export type FromWorker =
  | { type: "head"; id: number; status: number; headers: Headers }
  | { type: "data"; id: number; bytes: Uint8Array<ArrayBuffer> }
  | { type: "end"; id: number; error: string | null }
  /** Nothing goes on that an answer has left behind, such as an email. */
  | { type: "settled"; id: number }
  /** Asks for the next part of a body. */
  | { type: "more"; id: number }
  | { type: "log"; line: string }
  /** The first message: how the server runs, and if it is WebAssembly, why. */
  | { type: "runs"; as: "program"; pid: number | undefined }
  | { type: "runs"; as: "webassembly"; reason: string; isWanted: boolean }
  | { type: "ready" }
  /** The program ended. Nothing comes after this. */
  | { type: "stopped"; code: number };

/** Passed on without a copy. Everything else is so small that copying it takes less time. */
export const transferred = (message: ToWorker | FromWorker): ArrayBuffer[] =>
  "bytes" in message && message.bytes !== null ? [message.bytes.buffer] : [];
