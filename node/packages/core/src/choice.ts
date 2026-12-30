/* Decides how the server runs: as the program for this system, or as WebAssembly where that cannot be. */
import { EventEmitter } from "node:events";
import { createRequire } from "node:module";

import type { FromWorker, ToWorker, WorkerData } from "./messages.js";
import { Program } from "./program.js";
import type { Thread } from "./server.js";

export const waysToRun = ["auto", "program", "webassembly"] as const;
/** `auto` is the program, or WebAssembly if the program cannot run here. */
export type RunAs = (typeof waysToRun)[number];

const require = createRequire(import.meta.url);

/** Written out one by one, because tools that collect the files of an application look for exactly this. */
const programs: Record<string, () => string> = {
  "linux-x64": () => require.resolve("@plotgres/linux-x64/plotgres"),
  "linux-arm64": () => require.resolve("@plotgres/linux-arm64/plotgres"),
  "darwin-x64": () => require.resolve("@plotgres/darwin-x64/plotgres"),
  "darwin-arm64": () => require.resolve("@plotgres/darwin-arm64/plotgres"),
  "win32-x64": () => require.resolve("@plotgres/win32-x64/plotgres.exe"),
  "win32-arm64": () => require.resolve("@plotgres/win32-arm64/plotgres.exe"),
};

const versionOf = (name: string) => (require(name) as { version: string }).version;

/** The file of the program for this system, or why there is none. */
export function findProgram(system = `${process.platform}-${process.arch}`): { file: string } | { reason: string } {
  const find = programs[system];
  if (find === undefined) {
    return { reason: `there is no program for ${system}` };
  }
  const name = `@plotgres/${system}`;
  try {
    const file = find();
    const [found, own] = [versionOf(`${name}/package.json`), versionOf("../package.json")];
    return found === own
      ? { file }
      : { reason: `the package ${name} has the version ${found}, and @plotgres/core has ${own}` };
  } catch {
    return {
      reason: `the package ${name} is not installed. It is an optional dependency, which npm leaves out with --omit=optional, or if node_modules comes from another system`,
    };
  }
}

/**
 * Starts one of the two and passes everything on. There is never a second attempt once the program has started: if it
 * fails then, the reason is a setting or the database, and WebAssembly would only fail in the same way.
 */
export class Choice
  extends EventEmitter<{ message: [FromWorker]; error: [unknown]; exit: [number] }>
  implements Thread
{
  readonly #data: WorkerData;
  readonly #runAs: RunAs;
  readonly #startWorker: (data: WorkerData) => Thread;
  #thread: Thread | undefined;
  /** Messages from before it is clear who gets them. */
  #early: [message: ToWorker, transfer: ArrayBuffer[]][] = [];
  #trying: Program | undefined;
  #ended = false;

  constructor(data: WorkerData, runAs: RunAs, startWorker: (data: WorkerData) => Thread, find = findProgram) {
    super();
    this.#data = data;
    this.#runAs = runAs;
    this.#startWorker = startWorker;
    if (runAs === "webassembly") {
      this.#useWorker("the settings say so");
      return;
    }
    const found = find();
    if ("reason" in found) {
      this.#doWithout(found.reason);
      return;
    }
    try {
      const program = new Program(found.file, data);
      this.#trying = program;
      program.once("started", () => {
        this.#use(program, { type: "runs", as: "program", pid: program.pid });
      });
      program.once("refused", (reason) => {
        this.#doWithout(`${found.file} cannot be started: ${reason}`);
      });
    } catch (error) {
      this.#doWithout(`${found.file} cannot be started: ${(error as Error).message}`);
    }
  }

  postMessage(message: ToWorker, transfer: ArrayBuffer[]) {
    if (this.#ended) {
      return; // Nobody will ever get it, and it can have a large body.
    }
    if (this.#thread === undefined) {
      this.#early.push([message, transfer]);
    } else {
      this.#thread.postMessage(message, transfer);
    }
  }

  async terminate(): Promise<void> {
    this.#giveUp();
    await (this.#thread ?? this.#trying)?.terminate();
  }

  #doWithout(reason: string) {
    if (this.#ended) {
      return;
    }
    if (this.#early.some(([{ type }]) => type === "stop")) {
      this.#giveUp();
      this.emit("message", { type: "stopped", code: 0 });
    } else if (this.#runAs === "program") {
      this.#giveUp();
      // Not at once, because nobody listens yet.
      setImmediate(() => {
        this.emit("error", new Error(`it should run as a program, but ${reason}`));
      });
    } else {
      this.#useWorker(reason);
    }
  }

  /** Nothing runs, and nothing will. */
  #giveUp() {
    this.#ended = true;
    this.#early = [];
  }

  #useWorker(reason: string) {
    let worker: Thread;
    try {
      worker = this.#startWorker(this.#data);
    } catch (error) {
      // Often nobody could catch it, because a program was tried first.
      this.#giveUp();
      setImmediate(() => {
        this.emit("error", error);
      });
      return;
    }
    this.#use(worker, { type: "runs", as: "webassembly", reason, isWanted: this.#runAs === "webassembly" });
  }

  #use(thread: Thread, message: FromWorker) {
    this.#thread = thread;
    thread.on("message", (one) => {
      this.emit("message", one);
    });
    thread.on("error", (error) => {
      this.emit("error", error);
    });
    thread.on("exit", (code) => {
      this.emit("exit", code);
    });
    setImmediate(() => {
      this.emit("message", message);
    });
    for (const [one, transfer] of this.#early) {
      thread.postMessage(one, transfer);
    }
    this.#early = [];
  }
}
