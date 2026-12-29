/*
 * Runs the server of Plotgres as a program of its own, a child of this process. Everything goes through its standard
 * input and output, which nobody else can reach, and which close when this process ends, however that happens. Then the
 * program ends too. internal/nodepipe is the other half.
 */
import { type ChildProcessWithoutNullStreams, spawn } from "node:child_process";
import { EventEmitter } from "node:events";

import { byLine } from "./lines.js";
import type { FromWorker, Headers, ToWorker, WorkerData } from "./messages.js";
import type { Thread } from "./server.js";

/** A frame has a kind, the number of the request, the length of the content, and the content. */
const numberSize = 6;
const headerSize = 1 + numberSize + 4;

/** The first frame of the program, without a number and content. */
const hello = Buffer.concat([Buffer.from("p"), Buffer.alloc(headerSize - 1)]);

/** How long the program can take to say hello. The first time, a virus scanner can look at all of it. */
const mostToStart = 30_000;

/** What Windows needs to open connections. Nothing else of the environment is for the program. */
const ofSystem = ["SystemRoot", "SystemDrive", "windir"];

interface Events {
  message: [message: FromWorker];
  error: [error: Error];
  exit: [code: number];
  /** It runs here. From now on, a failure is one of Plotgres. */
  started: [];
  /** It cannot run here. Nothing has happened yet, and nothing follows. */
  refused: [reason: string];
}

export class Program extends EventEmitter<Events> implements Thread {
  readonly #child: ChildProcessWithoutNullStreams;
  readonly #closed = Promise.withResolvers<undefined>();
  #started = false;
  #gone = false;
  /** What came of a frame that is not complete. */
  #rest: Buffer[] = [];
  #waiting = 0;
  #needed = headerSize;

  /** Fails if this process may not start another one. */
  constructor(file: string, { settings, certificates, runtime }: WorkerData) {
    super();
    const env: Record<string, string> = { ...runtime };
    for (const name of process.platform === "win32" ? ofSystem : []) {
      env[name] = process.env[name] ?? "";
    }
    this.#child = spawn(file, ["in-node"], { env, stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
    this.#child.on("error", (error) => {
      if (this.#child.pid === undefined) {
        this.#refuse(error.message);
        this.#closed.resolve(undefined);
      }
    });
    // Without a pipe, there are no streams either, whatever the types say.
    if ((this.#child.stdout as unknown) === undefined) {
      throw new Error("there are too many open files");
    }
    const timer = setTimeout(() => { this.#refuse(`it did nothing for ${String(mostToStart / 1000)} seconds`); }, mostToStart);
    const words: string[] = [];
    this.#child.stderr.on("data", byLine((line) => {
      if (this.#started) {
        this.emit("message", { type: "log", line });
      } else if (words.length < 5) {
        words.push(line);
      }
    }));
    this.#child.stdout.on("data", (bytes: Buffer) => { this.#read(bytes); });
    this.once("started", () => {
      clearTimeout(timer);
      // Not before, so that no other program ever gets them.
      this.#write("s", 0, Buffer.from(JSON.stringify({ settings, certificates })));
    });
    this.once("refused", () => { clearTimeout(timer); });
    void this.#closed.promise.then(() => { clearTimeout(timer); });
    this.#child.stdin.on("error", () => undefined); // It ended, which "close" says too.
    this.#child.on("close", (code, signal) => {
      this.#closed.resolve(undefined);
      const how = signal === null ? `it ended with code ${String(code)}` : `it was ended by ${signal}`;
      if (this.#gone) {
        return; // Because it was refused, or somebody wanted it to end.
      }
      if (!this.#started) {
        this.#refuse([how, ...words].join(": "));
        return;
      }
      this.#gone = true;
      if (code === null) {
        this.emit("error", new Error(how));
      } else {
        this.emit("message", { type: "stopped", code });
      }
    });
  }

  get pid(): number | undefined { return this.#child.pid; }

  postMessage(message: ToWorker) {
    switch (message.type) {
      case "request": {
        const { id, method, url, headers, body } = message;
        const about = Buffer.from(JSON.stringify({ method, url, headers, in_parts: body === true }));
        const length = Buffer.allocUnsafe(4);
        length.writeUInt32BE(about.length);
        this.#write("r", id, length, about, ...(typeof body === "boolean" ? [] : [body]));
        break;
      }
      case "body":
        if (message.bytes === null) {
          this.#write("e", message.id);
        } else {
          this.#write("b", message.id, message.bytes);
        }
        break;
      case "taken": {
        const size = Buffer.allocUnsafe(4);
        size.writeUInt32BE(message.size);
        this.#write("t", message.id, size);
        break;
      }
      case "cancel":
        this.#write("c", message.id);
        break;
      case "stop":
        this.#write("q", 0);
    }
  }

  async terminate(): Promise<void> {
    if (!this.#gone) {
      this.#gone = true;
      this.#child.kill("SIGKILL");
    }
    await this.#closed.promise;
  }

  #refuse(reason: string) {
    if (!this.#started && !this.#gone) {
      this.#gone = true;
      this.#child.kill("SIGKILL");
      this.emit("refused", reason);
    }
  }

  #write(kind: string, number: number, ...content: Uint8Array[]) {
    const { stdin } = this.#child;
    if (!stdin.writable) {
      return;
    }
    const header = Buffer.allocUnsafe(headerSize);
    header.write(kind, 0, "latin1");
    header.writeUIntBE(number, 1, numberSize);
    header.writeUInt32BE(content.reduce((sum, { length }) => sum + length, 0), 1 + numberSize);
    stdin.cork();
    for (const part of [header, ...content]) {
      stdin.write(part);
    }
    stdin.uncork();
  }

  #read(bytes: Buffer) {
    this.#rest.push(bytes);
    this.#waiting += bytes.length;
    if (this.#waiting < this.#needed) {
      return;
    }
    let all = this.#rest.length === 1 ? bytes : Buffer.concat(this.#rest);
    this.#needed = headerSize;
    while (all.length >= headerSize) {
      if (!this.#started && !this.#greet(all.subarray(0, headerSize))) {
        return;
      }
      const end = headerSize + all.readUInt32BE(1 + numberSize);
      if (all.length < end) {
        this.#needed = end;
        break;
      }
      this.#receive(String.fromCharCode(all[0] ?? 0), all.readUIntBE(1, numberSize), all.subarray(headerSize, end));
      all = all.subarray(end);
    }
    this.#rest = all.length === 0 ? [] : [all];
    this.#waiting = all.length;
  }

  /** Whether the first frame is the hello. Another program can write anything there. */
  #greet(header: Buffer): boolean {
    if (this.#gone) {
      return false;
    }
    if (!header.equals(hello)) {
      this.#refuse("it is another program");
      return false;
    }
    this.#started = true;
    this.emit("started");
    return true;
  }

  #receive(kind: string, id: number, content: Buffer) {
    switch (kind) {
      case "h": {
        const { status, headers } = JSON.parse(content.toString()) as { status: number; headers: Headers };
        this.emit("message", { type: "head", id, status, headers });
        break;
      }
      case "d": // A copy, because the memory around it has parts of other answers.
        this.emit("message", { type: "data", id, bytes: new Uint8Array(content) });
        break;
      case "e":
        this.emit("message", { type: "end", id, error: content.length === 0 ? null : content.toString() });
        break;
      case "m":
        this.emit("message", { type: "more", id });
        break;
      case "y":
        this.emit("message", { type: "ready" });
    }
  }
}
