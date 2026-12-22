import DatabaseWorker from "./database.worker?worker";
import type { DatabaseSetup, FromDatabase, PostgresFiles, ToDatabase } from "./messages";

/** A PostgreSQL server in a worker. It does one thing at a time, and whoever uses it waits for each. */
export class Database {
  /** The version of PostgreSQL. */
  ready: Promise<string>;
  #worker: Worker | undefined;
  #onData: (bytes: Uint8Array<ArrayBuffer>) => void = () => {};
  #settle: ((outcome: FromDatabase) => void) | undefined;
  readonly #files: PostgresFiles;
  readonly #setup: DatabaseSetup;

  constructor(files: PostgresFiles, setup: DatabaseSetup) {
    this.#files = files;
    this.#setup = setup;
    this.ready = this.#open();
  }

  /** Sends messages of the PostgreSQL protocol, and gives the answer to onData while it arrives. */
  async execute(message: Uint8Array<ArrayBuffer>, onData: (bytes: Uint8Array<ArrayBuffer>) => void): Promise<void> {
    await this.ready;
    this.#onData = onData;
    await this.#send({ type: "execute", message }, [message.buffer]);
  }

  /** Gives up what runs, the only way to stop it, and starts again. What was only in memory is made again. */
  restart() {
    this.#worker?.terminate();
    this.#settle?.({ type: "failed", reason: "the query was stopped" });
    this.ready = this.#open();
  }

  async #open(): Promise<string> {
    const worker = new DatabaseWorker();
    this.#worker = worker;
    worker.onmessage = ({ data }: MessageEvent<FromDatabase>) => {
      if (data.type === "data") {
        this.#onData(data.bytes);
      } else {
        this.#settle?.(data);
      }
    };
    worker.onerror = (event) => { this.#settle?.({ type: "failed", reason: event.message }); };
    const answer = await this.#send({ type: "open", files: this.#files, ...this.#setup });
    return answer.type === "open" ? answer.version : "";
  }

  #send(message: ToDatabase, transfer: Transferable[] = []): Promise<FromDatabase> {
    return new Promise((resolve, reject) => {
      this.#settle = (outcome) => {
        this.#settle = undefined;
        if (outcome.type === "failed") {
          reject(new Error(outcome.reason));
        } else {
          resolve(outcome);
        }
      };
      this.#worker?.postMessage(message, transfer);
    });
  }
}
