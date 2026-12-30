/*
 * Runs the server of Plotgres, compiled to WebAssembly, with three PostgreSQL servers: one
 * for its own data, one with the shop and one with its support. internal/demo is its other half.
 */
import wasmExec from "../generated/wasm_exec.js?url";
import { findChartExample } from "./chartExamples";
import { createEmpty, Database, isMissing, isStopped } from "./database";
import { type Call, findHome, operator, signIn, visitor } from "./example";
import { loadFiles } from "./files";
import { type FromServer, type Headers, reasonOf, type ToServer, type WorkerScope } from "./messages";
import { createLooks } from "./people";
import people from "./people.sql?raw";
import { shopFor } from "./shop";
import { deleteOldStores, findStores, storeName } from "./stores";
import { support } from "./support";

const scope = self as unknown as WorkerScope<ToServer, FromServer>;
const server = "http://127.0.0.1:8080";

/** The part of internal/demo that JavaScript gives, and `request`, which Go adds. */
interface Host {
  databases: { address: string; exclusive: boolean; version: string; login: string; turn: number }[];
  /** Refuses a database that is not there. */
  connect: (index: number) => Promise<void>;
  execute: (
    index: number,
    message: Uint8Array<ArrayBuffer>,
    onData: (bytes: Uint8Array<ArrayBuffer>) => void,
  ) => Promise<void>;
  restart: (index: number) => void;
  request?: (
    method: string,
    url: string,
    headers: Headers,
    body: Uint8Array<ArrayBuffer> | null,
    onHead: Answer["onHead"],
    onData: Answer["onData"],
    onEnd: Answer["onEnd"],
  ) => () => void;
}

/** What wasm_exec.js of the Go distribution adds to the global object. */
interface GoGlobals {
  Go: new () => {
    env: Record<string, string>;
    importObject: WebAssembly.Imports;
    run: (instance: WebAssembly.Instance) => Promise<void>;
  };
  fs: { writeSync: (file: number, bytes: Uint8Array) => number };
  plotgresDemo: Host;
}

let host: Host;
let metadata: Database;
/** Browsers do not let programs set cookies, so the session is kept here. */
let cookie: string | undefined;
const running = new Map<number, () => void>();

interface Answer {
  onHead: (status: number, headers: Headers) => void;
  onData: (bytes: Uint8Array<ArrayBuffer>) => void;
  onEnd: (error: string | null) => void;
}

function send(
  method: string,
  path: string,
  headers: Headers,
  body: Uint8Array<ArrayBuffer> | null,
  { onHead, onData, onEnd }: Answer,
) {
  if (host.request === undefined) {
    throw new Error("The server does not run.");
  }
  return host.request(
    method,
    server + path,
    cookie === undefined ? headers : [...headers, ["Cookie", cookie]],
    body,
    (status, received) => {
      for (const [name, value] of received) {
        if (name === "Set-Cookie") {
          const [pair = ""] = value.split(";");
          cookie = pair.endsWith("=") ? undefined : pair;
        }
      }
      onHead(
        status,
        received.filter(([name]) => name !== "Set-Cookie"),
      );
    },
    onData,
    onEnd,
  );
}

/** Not a query: its history, and its result if it has a schedule, can be stored a little later. */
const changesSomething = (method: string, path: string) =>
  method !== "GET" && !/\/(?:run|export|compile|choices|json-keys)$/.test(path);

/** A request of the demo itself. */
const call: Call = (method, path, body) =>
  new Promise((resolve, reject) => {
    let status = 0;
    const parts: Uint8Array<ArrayBuffer>[] = [];
    const bytes = body === undefined ? null : new TextEncoder().encode(JSON.stringify(body));
    send(method, path, [["Content-Type", "application/json"]], bytes, {
      onHead: (code) => {
        status = code;
      },
      onData: (part) => {
        parts.push(part);
      },
      onEnd: (error) => {
        if (error !== null) {
          reject(new Error(error));
          return;
        }
        new Blob(parts).text().then((text) => {
          resolve({ status, body: text.startsWith("{") ? (JSON.parse(text) as object) : {} });
        }, reject);
      },
    });
  });

const looks = createLooks(call, operator, visitor);

/** Passes the log of the server to the console, and finds the token of the setup in it. */
function readLog(onSetupToken: (token: string) => void) {
  const decoder = new TextDecoder();
  let pending = "";
  return (_: number, bytes: Uint8Array) => {
    pending += decoder.decode(bytes, { stream: true });
    const lines = pending.split("\n");
    pending = lines.pop() ?? "";
    for (const line of lines) {
      const token = /"setup_token":"([^"]+)"/.exec(line)?.[1];
      if (token !== undefined) {
        onSetupToken(token);
      } else {
        console.debug(line);
      }
    }
    return bytes.length;
  };
}

async function start(persistent: boolean, timeZone: string, example: string | undefined) {
  const files = loadFiles((loaded, total) => {
    scope.postMessage({ type: "loading", loaded, total });
  });
  files.server.catch(() => undefined); // Waited for below.
  const postgres = await files.postgres;
  const empty = await createEmpty(postgres);
  const { known, outdated } = persistent ? await findStores() : { known: false, outdated: false };
  metadata = new Database(postgres, { store: persistent ? storeName : undefined, empty: known ? undefined : empty });
  metadata.onNotStored = () => {
    scope.postMessage({ type: "notStored" });
  };
  const shopAndSupport = new Database(postgres, { sql: shopFor(timeZone) + people, empty, second: support });
  // Nobody waits for this, because the app can open before.
  shopAndSupport.ready.catch((error: unknown) => {
    scope.postMessage({ type: "failed", reason: reasonOf(error) });
  });
  shopAndSupport.onNotRestarted = () => {
    scope.postMessage({ type: "notRestarted" });
  };
  const databases = [metadata, shopAndSupport, shopAndSupport];
  const [module, , ...versions] = await Promise.all([
    files.server.then((compiled) => {
      scope.postMessage({ type: "starting" });
      return compiled;
    }),
    import(/* @vite-ignore */ wasmExec),
    ...databases.map(({ version }) => version),
  ]);

  host = {
    databases: [
      { address: "127.0.0.1:5432", exclusive: true, login: "", turn: 0 },
      { address: "127.0.0.1:5433", exclusive: false, login: "SET SESSION AUTHORIZATION plotgres_reader", turn: 1 },
      // The shop asks it in the middle of a query, so only one of the two works at a time.
      { address: "127.0.0.1:5434", exclusive: false, login: "SET SESSION AUTHORIZATION support_reader", turn: 1 },
    ].map((settings, index) => ({ ...settings, version: versions[index] ?? "" })),
    execute: async (index, message, onData) => {
      try {
        await databases[index]?.execute(message, onData, index === 2);
      } catch (error) {
        if (index === 0) {
          scope.postMessage({ type: "failed", reason: reasonOf(error) });
        } else if (!isStopped(error) && !isMissing(error)) {
          databases[index]?.restart(); // It broke, for example because the memory was full.
        }
        throw error;
      }
    },
    connect: async (index) => {
      if (index === 2) {
        await shopAndSupport.ready.catch(() => undefined); // The first query tells what is wrong.
        if (shopAndSupport.isAlone) {
          throw new Error("The database is missing.");
        }
      }
    },
    restart: (index) => {
      if (index === 0) {
        scope.postMessage({ type: "failed", reason: "The database of Plotgres crashed." });
      } else {
        databases[index]?.restart();
      }
    },
  };
  const globals = globalThis as unknown as GoGlobals;
  globals.plotgresDemo = host;
  let setupToken: string | undefined;
  globals.fs.writeSync = readLog((token) => {
    setupToken = token;
  });

  const go = new globals.Go();
  go.env = {
    // One connection, because PGlite has one session.
    PLOTGRES_DATABASE_URL: "postgres://postgres@127.0.0.1:5432/postgres?sslmode=disable&pool_max_conns=1",
    PLOTGRES_LISTEN_ADDRESS: "127.0.0.1:8080",
    // Not a secret: what it encrypts is in the same browser.
    PLOTGRES_ENCRYPTION_KEY: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
  };
  const stopped = go.run(await WebAssembly.instantiate(module, go.importObject)).then(() => {
    throw new Error("The server stopped. The console has its log.");
  });
  stopped.catch((error: unknown) => {
    scope.postMessage({ type: "failed", reason: reasonOf(error) });
  });
  while ((await call("GET", "/readyz")).status !== 200) {
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  await signIn(call, setupToken, timeZone);
  await metadata.stored();
  const home = (example === undefined ? undefined : await findChartExample(call, example)) ?? (await findHome(call));
  scope.postMessage({ type: "ready", home, updated: outdated });
  if (persistent) {
    // Last, so that somebody who leaves before still learns about it at the next visit.
    deleteOldStores().catch((error: unknown) => {
      console.warn("Data of an older demo could not be deleted.", error);
    });
  }
}

scope.onmessage = ({ data }) => {
  switch (data.type) {
    case "start":
      start(data.persistent, data.timeZone, data.example).catch((error: unknown) => {
        console.error(error);
        scope.postMessage({ type: "failed", reason: reasonOf(error) });
      });
      break;
    case "request": {
      const { id, method, path, headers, body } = data;
      const answered = looks.answer(method, path, body);
      if (answered !== undefined) {
        answered.then(
          ({ status, body: answer }) => {
            scope.postMessage({ type: "head", id, status, headers: [["Content-Type", "application/json"]] });
            if (status !== 204) {
              const bytes = new TextEncoder().encode(JSON.stringify(answer));
              scope.postMessage({ type: "data", id, bytes }, [bytes.buffer]);
            }
            scope.postMessage({ type: "end", id, error: null });
          },
          (error: unknown) => {
            scope.postMessage({ type: "end", id, error: reasonOf(error) });
          },
        );
        break;
      }
      running.set(
        id,
        send(method, path, headers, body, {
          onHead: (status, received) => {
            const head = () => {
              scope.postMessage({ type: "head", id, status, headers: received });
            };
            if (status === 204 && changesSomething(method, path)) {
              void metadata.stored().then(head); // The app does not wait for the end of such an answer.
            } else {
              head();
            }
          },
          onData: (bytes) => {
            scope.postMessage({ type: "data", id, bytes }, [bytes.buffer]);
          },
          onEnd: (error) => {
            running.delete(id);
            const end = () => {
              scope.postMessage({ type: "end", id, error });
            };
            if (changesSomething(method, path)) {
              void metadata.stored().then(end); // So that reloading the page at once loses nothing.
            } else {
              end();
            }
          },
        }),
      );
      break;
    }
    case "cancel":
      running.get(data.id)?.();
  }
};
