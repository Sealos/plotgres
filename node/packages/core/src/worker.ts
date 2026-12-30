/*
 * Runs the server of Plotgres, which is a Go program compiled to WebAssembly, in a thread of its own.
 * internal/nodehost and internal/jshost are its other half.
 */
import fs from "node:fs";
import path from "node:path";
import { parentPort, workerData } from "node:worker_threads";
import { brotliDecompressSync } from "node:zlib";

import { byLine } from "./lines.js";
import { type FromWorker, type Headers, type ToWorker, transferred, type WorkerData } from "./messages.js";
import { peer } from "./options.js";
import { createSockets } from "./sockets.js";

/** The address where the server listens. It exists only inside of the program. */
const address = "127.0.0.1:8080";
/** How much of an answer can wait for a client. Then the server waits, as it does for a full socket. */
const mostWaiting = 256 << 10;

type Bytes = Uint8Array<ArrayBuffer>;

/** Node has it, but its types do not. */
declare const WebAssembly: {
  compile: (bytes: Uint8Array) => Promise<object>;
  instantiate: (module: object, imports: object) => Promise<object>;
};

interface Host {
  settings: WorkerData["settings"];
  certificates: string;
  peer: string;
  sockets: ReturnType<typeof createSockets>;
  /** Go adds the rest. */
  request?: (
    method: string,
    url: string,
    headers: Headers,
    body: Bytes | (() => Promise<Bytes | null>) | null,
    onHead: (status: number, headers: Headers) => void,
    onData: (bytes: Bytes) => Promise<void> | undefined,
    onEnd: (error: string | null) => void,
  ) => () => void;
  stop?: () => void;
  settled?: (done: () => void) => void;
}

/** What wasm_exec.js of the Go distribution adds to the global object, and what it expects there. */
interface Globals {
  Go: new () => {
    env: Record<string, string>;
    exit: (code: number) => void;
    importObject: object;
    run: (instance: object) => Promise<void>;
    _scheduledTimeouts: Map<number, NodeJS.Timeout>;
  };
  fs: object;
  path: typeof path;
  fetch: unknown;
  plotgresHost: Host;
}

/** A request that the server works on. */
interface Running {
  /** Gives it up. */
  cancel?: (() => void) | undefined;
  waiting: number;
  /** Lets the server go on when the client took enough. */
  goOn?: (() => void) | undefined;
  /** Takes the next part of the body. */
  give?: ((bytes: Bytes | null) => void) | undefined;
}

if (parentPort === null) {
  throw new Error("This file runs only as a worker of Plotgres.");
}
const port = parentPort;
const { settings, certificates, runtime } = workerData as WorkerData;
const post = (message: FromWorker) => {
  port.postMessage(message, transferred(message));
};
const running = new Map<number, Running>();
const host: Host = {
  settings: [...settings, ["PLOTGRES_LISTEN_ADDRESS", address]],
  certificates,
  peer,
  sockets: createSockets(),
};
let listening = false;
let stopping = false;
/** Messages from before the server listens. */
let early: ToWorker[] = [];

/** Go writes its log like this. The rest are files that settings name. */
function filesWithLog() {
  const pass = byLine((line) => {
    post({ type: "log", line });
  });
  const write = (bytes: Uint8Array) => {
    pass(bytes);
    return bytes.length;
  };
  const isLog = (file: number) => file === 1 || file === 2;
  return {
    ...fs,
    writeSync: (file: number, bytes: Uint8Array) => (isLog(file) ? write(bytes) : fs.writeSync(file, bytes)),
    write(
      file: number,
      bytes: Uint8Array,
      offset: number,
      length: number,
      position: number | null,
      done: (error: Error | null, written: number) => void,
    ) {
      if (isLog(file)) {
        done(null, write(bytes.subarray(offset, offset + length)));
      } else {
        fs.write(file, bytes, offset, length, position, done);
      }
    },
  };
}

function start({ id, method, url, headers, body }: Extract<ToWorker, { type: "request" }>) {
  const one: Running = { waiting: 0 };
  running.set(id, one);
  one.cancel = host.request?.(
    method,
    `http://${address}${url}`,
    headers,
    typeof body !== "boolean"
      ? body
      : body
        ? () =>
            new Promise((resolve) => {
              if (running.get(id) === one) {
                one.give = resolve;
                post({ type: "more", id });
              } else {
                resolve(null);
              }
            })
        : null,
    (status, answered) => {
      post({ type: "head", id, status, headers: answered });
    },
    (bytes) => {
      one.waiting += bytes.length;
      post({ type: "data", id, bytes });
      return one.waiting < mostWaiting || running.get(id) !== one
        ? undefined
        : new Promise((resolve) => {
            one.goOn = resolve;
          });
    },
    (error) => {
      finish(id, one);
      post({ type: "end", id, error });
    },
  );
}

/** Go waits for every promise, so none may stay open. */
function finish(id: number, one: Running) {
  running.delete(id);
  one.goOn?.();
  one.give?.(null);
}

function receive(message: ToWorker) {
  if (message.type === "stop") {
    stopping = true;
    host.stop?.();
    return;
  }
  if (!listening) {
    early.push(message);
    return;
  }
  if (message.type === "settle") {
    host.settled?.(() => {
      post({ type: "settled", id: message.id });
    });
    return;
  }
  if (message.type === "request") {
    start(message);
    return;
  }
  const one = running.get(message.id);
  if (one === undefined) {
    return; // It ended in the meantime.
  }
  switch (message.type) {
    case "body": {
      const { give } = one;
      one.give = undefined;
      give?.(message.bytes);
      break;
    }
    case "taken":
      one.waiting -= message.size;
      if (one.waiting < mostWaiting) {
        one.goOn?.();
        one.goOn = undefined;
      }
      break;
    case "cancel":
      one.cancel?.();
      finish(message.id, one);
  }
}

/** Asks the server itself, without a message to the other thread. */
const statusOf = (url: string) =>
  new Promise<number>((resolve) => {
    let status = 0;
    host.request?.(
      "GET",
      `http://${address}${url}`,
      [["Host", "localhost"]],
      null,
      (code) => {
        status = code;
      },
      () => undefined,
      () => {
        resolve(status);
      },
    );
  });

/** Passes requests on once the server listens, and tells when it can do its work. */
async function watch() {
  for (let pause = 5; ; pause = Math.min(pause * 2, 100)) {
    const status = await statusOf("/readyz");
    if (status !== 0 && !listening) {
      listening = true;
      const messages = early;
      early = [];
      messages.forEach(receive);
    }
    if (status === 200) {
      post({ type: "ready" });
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, pause));
  }
}

port.on("message", receive);
const globals = globalThis as unknown as Globals;
globals.plotgresHost = host;
globals.fs = filesWithLog();
globals.path = path;
// Go's HTTP client would use it if somebody forgot to give it a dialer, and nobody would check the address.
globals.fetch = undefined;
// Written out one by one, because tools that collect the files of an application look for exactly this.
await import(new URL("../server/wasm_exec.js", import.meta.url).href);
const go = new globals.Go();
go.env = runtime;
let code = 0;
go.exit = (status) => {
  code = status;
};
const { size } = JSON.parse(fs.readFileSync(new URL("../server/plotgres.json", import.meta.url), "utf8")) as {
  size: number;
};
// In one piece of the right size, which is given back at once. Unpacking and compiling it as a stream takes 45 to 80 MB
// more, which the process then keeps.
const compiled = await WebAssembly.compile(
  brotliDecompressSync(fs.readFileSync(new URL("../server/plotgres.wasm.br", import.meta.url)), {
    chunkSize: size + 1,
  }),
);
const instance = await WebAssembly.instantiate(compiled, go.importObject);
if (!(stopping as boolean)) {
  const stopped = go.run(instance); // It runs until it waits for something, so request and stop are there now.
  void watch();
  await stopped;
  // Go sets timers that would wake up a program that is gone, which is an error.
  for (const timer of go._scheduledTimeouts.values()) {
    clearTimeout(timer);
  }
}
post({ type: "stopped", code });
