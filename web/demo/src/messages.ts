/* What the page, the worker of the server and those of the databases tell each other. */

/** Compressed files that are loaded before anything can start, see prepare.ts. */
export type FileName = "server" | "postgres" | "postgresFiles" | "initdb";

export type Headers = readonly (readonly [name: string, value: string])[];

/** From the page to the server. `id` is chosen by the page. */
export type ToServer =
  /** `example` is the identifier of a question or a dashboard in docs/examples/charts that opens first. */
  | { type: "start"; persistent: boolean; timeZone: string; example: string | undefined }
  | {
      type: "request";
      id: number;
      method: string;
      path: string;
      headers: Headers;
      body: Uint8Array<ArrayBuffer> | null;
    }
  | { type: "cancel"; id: number };

export type FromServer =
  | { type: "loading"; loaded: number; total: number }
  | { type: "starting" }
  /**
   * `home` is the page of the web app to open first, if it is still there. `updated` means
   * that an older demo left data here, which did not fit any more.
   */
  | { type: "ready"; home: string | undefined; updated: boolean }
  /** The browser refused to keep a change, for example because its storage is full. */
  | { type: "notStored" }
  /** The shop could not be made again, for example because its files are gone. */
  | { type: "notRestarted" }
  /** Nothing works any more. */
  | { type: "failed"; reason: string }
  | { type: "head"; id: number; status: number; headers: Headers }
  | { type: "data"; id: number; bytes: Uint8Array<ArrayBuffer> }
  | { type: "end"; id: number; error: string | null };

export interface PostgresFiles {
  postgres: WebAssembly.Module;
  initdb: WebAssembly.Module;
  postgresFiles: Blob;
}

/** What a database is made of. */
export interface DatabaseSetup {
  /** The files of an empty one, see `createEmpty`. Not needed if it is in IndexedDB already. */
  empty?: Blob | undefined;
  /** Its name in IndexedDB, or undefined to keep it only in memory. */
  store?: string | undefined;
  /** Runs once, when it is new. */
  sql?: string;
  /** Another server in the same thread, which the first can ask while it works. */
  second?: SecondDatabase;
}

export interface SecondDatabase {
  sql: string;
  /** Runs in the first one, also if the second could not be made. */
  combine: string;
  /** Runs there afterwards, and reads the second. */
  analyze: string;
  /** Files whose content is the answer of the other database to a query. */
  filesHere: Record<string, string>;
  filesThere: Record<string, string>;
}

/** From the server to a database. */
export type ToDatabase =
  | ({ type: "open"; files: PostgresFiles } & DatabaseSetup)
  /** Answered with `created`. */
  | { type: "create"; files: PostgresFiles }
  /** Messages of the PostgreSQL protocol. */
  | { type: "execute"; message: Uint8Array<ArrayBuffer>; second: boolean }
  /** Answered with `stored`, once every change so far is in IndexedDB. */
  | { type: "store" };

/** `done` and `failed` are about the message before, because only one is executed at a time. */
export type FromDatabase =
  | { type: "open"; version: string }
  /** Comes after `open`, once it can be used: with the second database, unless that could not be made. */
  | { type: "complete"; isAlone: boolean }
  | { type: "created"; empty: Blob }
  | { type: "data"; bytes: Uint8Array<ArrayBuffer> }
  | { type: "done" }
  | { type: "stored" }
  /** Comes before `stored` if it did not work. */
  | { type: "notStored" }
  | { type: "failed"; reason: string };

/** `self` in a worker, whose types cannot be used together with those of a page. */
export interface WorkerScope<Received, Sent> {
  onmessage: ((event: MessageEvent<Received>) => void) | null;
  postMessage(message: Sent, transfer?: Transferable[]): void;
}

export const reasonOf = (error: unknown) =>
  error instanceof Error ? `${error.name}: ${error.message}` : String(error);
