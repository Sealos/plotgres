import { type FromWorker, type ToWorker, transferred } from "./messages.js";
import type { LogEntry } from "./options.js";

/** What runs the server: a worker thread with WebAssembly, or a program (program.ts). Tests have another one. */
export interface Thread {
  postMessage: (message: ToWorker, transfer: ArrayBuffer[]) => void;
  terminate: () => Promise<unknown>;
  on: ((event: "message", listener: (message: FromWorker) => void) => unknown) &
    ((event: "error", listener: (error: unknown) => void) => unknown) &
    ((event: "exit", listener: (code: number) => void) => unknown);
}

export type AboutRequest = Extract<FromWorker, { id: number }>;

/** Who learns what happens. A module that is loaded again brings new ones. */
export interface Listeners {
  /** Whether the log has the level `debug`. */
  isDebug: boolean;
  log: (entry: LogEntry) => unknown;
  onError?: ((error: Error) => unknown) | undefined;
  waitUntil?: ((work: Promise<unknown>) => unknown) | undefined;
}

/** The server takes 8 seconds for its requests, as when it gets SIGTERM, and then ends its work in the background. */
const mostToStop = 20_000;

/**
 * How long requests wait for the start. It usually takes less than a second, and nobody should get an error for that. If
 * the tables are changed for longer, the server answers that it is starting.
 */
const longestStart = 10_000;

/**
 * The server, in a worker or a program, from its start to its end. It never starts again by itself: a mistake in the settings
 * would do so for ever, and whoever runs the application has something that restarts it.
 */
export class Server {
  readonly ready: Promise<void>;
  /** Why it does not answer, or undefined while it does. */
  stopped: "failed" | "closed" | undefined;
  listeners: Listeners;

  readonly #thread: Thread;
  readonly #requests = new Map<number, (message: AboutRequest) => void>();
  /** The first lines that are not in the format of the log, which say why the program ended. */
  readonly #words: string[] = [];
  readonly #ready = Promise.withResolvers<undefined>();
  readonly #ended = Promise.withResolvers<undefined>();
  #last = 0;
  /** Messages from before the server is ready, or undefined afterwards. */
  #early: ToWorker[] | undefined = [];
  readonly #startTimer: NodeJS.Timeout;
  #gone = false;
  #closing: Promise<void> | undefined;

  constructor(start: () => Thread, listeners: Listeners) {
    this.listeners = listeners;
    this.ready = this.#ready.promise;
    this.ready.catch(() => undefined); // Nobody has to wait for it, and the log has the reason too.
    this.#startTimer = setTimeout(() => {
      this.#open();
    }, longestStart);
    this.#startTimer.unref(); // What runs the server keeps the process running.
    this.#thread = start();
    this.#thread.on("message", (message) => {
      this.#receive(message);
    });
    this.#thread.on("error", (error) => {
      this.#end(error instanceof Error ? error : new Error(String(error)));
    });
    this.#thread.on("exit", (code) => {
      this.#end(new Error(`its thread ended with code ${String(code)}`));
    });
  }

  /** Sends a request. `answer` gets every message about it until its end, also if the server stops. */
  request(
    message: Omit<Extract<ToWorker, { type: "request" }>, "type" | "id">,
    answer: (message: AboutRequest) => void,
  ): number {
    const id = ++this.#last;
    this.#requests.set(id, answer);
    this.send({ type: "request", id, ...message });
    return id;
  }

  send(message: ToWorker) {
    if (message.type === "cancel") {
      this.#requests.delete(message.id);
    }
    // Health checks get their answer as soon as there is one.
    if (
      this.#early !== undefined &&
      !(message.type === "request" && /\/(?:healthz|readyz)(?:\?|$)/.test(message.url))
    ) {
      this.#early.push(message);
    } else {
      this.#thread.postMessage(message, transferred(message));
    }
  }

  /** Lets the requests go on that waited for the start. */
  #open() {
    clearTimeout(this.#startTimer);
    const early = this.#early ?? [];
    this.#early = undefined;
    for (const message of early) {
      this.#thread.postMessage(message, transferred(message));
    }
  }

  /** Settles when nothing goes on that an answer has left behind. It never fails. */
  settled(): Promise<void> {
    if (this.stopped !== undefined) {
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      const id = ++this.#last;
      this.#requests.set(id, () => {
        this.#requests.delete(id);
        resolve();
      });
      this.send({ type: "settle", id });
    });
  }

  /** Tells the application, and so its host, about work that goes on after an answer. */
  waitUntil(work: () => Promise<unknown>) {
    if (this.listeners.waitUntil !== undefined) {
      this.#tell(() => this.listeners.waitUntil?.(work()));
    }
  }

  write(level: LogEntry["level"], msg: string, more?: object) {
    this.#tell(() => this.listeners.log({ time: new Date().toISOString(), level, msg, ...more }));
  }

  /** What helps someone who puts Plotgres into an application. */
  debug(msg: string, more?: object) {
    if (this.listeners.isDebug) {
      this.write("DEBUG", msg, more);
    }
  }

  close(): Promise<void> {
    this.#closing ??= this.#close();
    return this.#closing;
  }

  async #close() {
    if (this.stopped === undefined) {
      this.stopped = "closed";
      this.#thread.postMessage({ type: "stop" }, []);
      const timer = setTimeout(() => {
        this.write("WARN", "Plotgres did not stop in time, so it was ended by force");
        this.#end(undefined);
      }, mostToStop);
      await this.#ended.promise;
      clearTimeout(timer);
    }
    await this.#thread.terminate();
  }

  #receive(message: FromWorker) {
    switch (message.type) {
      case "log":
        this.#pass(message.line);
        break;
      case "runs":
        if (message.as === "program") {
          this.write("INFO", "Plotgres runs as a program of its own", { runs_as: message.as, pid: message.pid });
        } else {
          this.write(
            message.isWanted ? "INFO" : "WARN",
            "Plotgres runs as WebAssembly in a thread, which is slower and needs more memory",
            { runs_as: message.as, reason: message.reason },
          );
        }
        break;
      case "ready":
        this.#ready.resolve(undefined);
        this.#open();
        break;
      case "stopped": {
        const words = this.#words.join("\n").replace(/^plotgres: /, "");
        this.#end(
          message.code === 0 && this.stopped === "closed"
            ? undefined
            : new Error(words === "" ? `it ended with code ${String(message.code)}` : words),
        );
        break;
      }
      default: {
        const answer = this.#requests.get(message.id);
        if (message.type === "end") {
          this.#requests.delete(message.id);
        }
        answer?.(message);
      }
    }
  }

  /** A mistake in a function of the application must not end it from here, where it cannot catch anything. */
  #tell(listener: () => unknown) {
    const report = (error: unknown) => {
      console.error("A function that the application gave to Plotgres failed:", error);
    };
    try {
      Promise.resolve(listener()).catch(report); // The function can be asynchronous too.
    } catch (error) {
      report(error);
    }
  }

  #pass(line: string) {
    const entry = entryOf(line);
    if (entry !== undefined) {
      this.#tell(() => this.listeners.log(entry));
    } else if (this.#words.length < 40) {
      // Of a crash, the rest is only where each part of the program was.
      this.#words.push(line);
    }
  }

  /** The server is gone. Only the first call counts, because a thread that ends says so in several ways. */
  #end(cause: Error | undefined) {
    if (this.#gone) {
      return;
    }
    this.#gone = true;
    clearTimeout(this.#startTimer);
    const wanted = this.stopped === "closed";
    this.stopped ??= "failed";
    for (const [id, answer] of this.#requests) {
      answer({ type: "end", id, error: "Plotgres stopped" });
    }
    this.#requests.clear();
    this.#early = undefined; // Requests that waited can have large bodies.
    const error = cause && new Error(`Plotgres stopped: ${cause.message}`, { cause });
    this.#ready.reject(error ?? new Error("Plotgres was closed before it was ready"));
    this.#ended.resolve(undefined);
    if (error !== undefined) {
      if (!wanted) {
        void this.#thread.terminate();
      }
      this.write("ERROR", error.message);
      if (!wanted) {
        this.#tell(() => this.listeners.onError?.(error));
      }
    }
  }
}

function entryOf(line: string): LogEntry | undefined {
  try {
    return line.startsWith("{") ? (JSON.parse(line) as LogEntry) : undefined;
  } catch {
    return undefined;
  }
}
