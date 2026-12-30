import DatabaseWorker from "./database.worker?worker";
import type { DatabaseSetup, FromDatabase, PostgresFiles, ToDatabase } from "./messages";

const stopped = "the query was stopped";
/** An error without a message means that the script of the worker is missing. */
const notLoaded = "the database could not be loaded";

const missing = "the second database could not be made";

/** Whether only the second database is missing, so that starting again would not help. */
export const isMissing = (error: unknown) => error instanceof Error && error.message === missing;

/** Whether `restart` ended what ran. */
export const isStopped = (error: unknown) => error instanceof Error && error.message === stopped;

/**
 * The files of a new PostgreSQL server. Making them takes a lot of memory, which a browser
 * gets back only from a worker that ends.
 */
export function createEmpty(files: PostgresFiles): Promise<Blob> {
  const worker = new DatabaseWorker();
  return new Promise<Blob>((resolve, reject) => {
    worker.onmessage = ({ data }: MessageEvent<FromDatabase>) => {
      if (data.type === "created") {
        resolve(data.empty);
      } else {
        reject(new Error(data.type === "failed" ? data.reason : data.type));
      }
    };
    worker.onerror = (event) => {
      reject(new Error(event.message || notLoaded));
    };
    worker.postMessage({ type: "create", files } satisfies ToDatabase);
  }).finally(() => {
    worker.terminate();
  });
}

/** A PostgreSQL server in a worker. It does one thing at a time, and whoever uses it waits for each. */
export class Database {
  /** The version of PostgreSQL, before the database can be used. */
  version: Promise<string>;
  /** When it can be used. */
  ready: Promise<void>;
  /** Whether the second database could not be made. Known when it is ready. */
  isAlone = false;
  /** Called if the browser refuses to keep changes. */
  onNotStored: (() => void) | undefined;
  /** Called if it does not open again after `restart`. */
  onNotRestarted: (() => void) | undefined;
  #worker: Worker | undefined;
  #onData: ((bytes: Uint8Array<ArrayBuffer>) => void) | undefined;
  #settle: ((outcome: FromDatabase) => void) | undefined;
  #opening = false;
  /** Gives up what waits until the database is open. */
  #stopWaiting: (() => void) | undefined;
  readonly #onStored: (() => void)[] = [];
  readonly #files: PostgresFiles;
  readonly #setup: DatabaseSetup;

  constructor(files: PostgresFiles, setup: DatabaseSetup) {
    this.#files = files;
    this.#setup = setup;
    ({ version: this.version, ready: this.ready } = this.#open());
  }

  /** Sends messages of the PostgreSQL protocol, and gives the answer to onData while it arrives. */
  async execute(
    message: Uint8Array<ArrayBuffer>,
    onData: (bytes: Uint8Array<ArrayBuffer>) => void,
    second = false,
  ): Promise<void> {
    await new Promise<void>((resolve, reject) => {
      this.#stopWaiting = () => {
        reject(new Error(stopped));
      };
      this.ready.then(() => {
        resolve();
      }, reject);
    });
    if (second && this.isAlone) {
      throw new Error(missing);
    }
    this.#onData = onData;
    await this.#send({ type: "execute", message, second }, [message.buffer]);
  }

  /** Resolves once every change so far survives the end of the page. */
  stored(): Promise<void> {
    return new Promise((resolve) => {
      this.#onStored.push(resolve);
      this.#worker?.postMessage({ type: "store" } satisfies ToDatabase);
    });
  }

  /** Gives up what runs, the only way to stop it, and starts again. What was only in memory is made again. */
  restart() {
    if (this.#opening) {
      this.#stopWaiting?.(); // It is new already, and making it again would only take longer.
      return;
    }
    this.#worker?.terminate();
    this.#settle?.({ type: "failed", reason: stopped });
    ({ version: this.version, ready: this.ready } = this.#open());
    this.ready.catch(() => {
      this.onNotRestarted?.();
    });
  }

  #open() {
    const worker = new DatabaseWorker();
    this.#worker = worker;
    worker.onmessage = ({ data }: MessageEvent<FromDatabase>) => {
      if (data.type === "data") {
        this.#onData?.(data.bytes);
      } else if (data.type === "stored") {
        this.#onStored.shift()?.();
      } else if (data.type === "notStored") {
        this.onNotStored?.();
      } else {
        this.#settle?.(data);
      }
    };
    worker.onerror = (event) => {
      this.#settle?.({ type: "failed", reason: event.message || notLoaded });
    };
    this.#opening = true;
    const version = this.#send({ type: "open", files: this.#files, ...this.#setup }).then((answer) =>
      answer.type === "open" ? answer.version : "",
    );
    const ready = version
      .then(() => this.#next())
      .then((answer) => {
        this.isAlone = answer.type === "complete" && answer.isAlone;
      })
      .finally(() => {
        this.#opening = false;
      });
    // Whoever needs one of them learns about it.
    version.catch(() => undefined);
    ready.catch(() => undefined);
    return { version, ready };
  }

  #send(message: ToDatabase, transfer: Transferable[] = []): Promise<FromDatabase> {
    const answer = this.#next();
    this.#worker?.postMessage(message, transfer);
    return answer;
  }

  /** What the worker says next, apart from data. */
  #next(): Promise<FromDatabase> {
    return new Promise((resolve, reject) => {
      this.#settle = (outcome) => {
        this.#settle = undefined;
        if (outcome.type === "failed") {
          reject(new Error(outcome.reason));
        } else {
          resolve(outcome);
        }
      };
    });
  }
}
