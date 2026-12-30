import { createHash } from "node:crypto";

import type { RunAs } from "./choice.js";
import { isOwn } from "./exchange.js";
import type { WorkerData } from "./messages.js";
import { answerNode, type NodeContext, type NodeRequest, type NodeResponse } from "./node.js";
import { type LogEntry, type PlotgresOptions, read } from "./options.js";
import { type Listeners, Server, type Thread } from "./server.js";
import { answerWeb, type WebContext } from "./web.js";

/** Answers the requests for Plotgres. It is a middleware for Express, Connect and `http.createServer`. */
export interface Plotgres {
  (request: NodeRequest, response: NodeResponse, next?: (error?: unknown) => void): void;
  /** The same, for a framework that knows more about the request than Node. */
  answer: (request: NodeRequest, response: NodeResponse, context?: NodeContext) => void;
  /** The same for frameworks with the `Request` and `Response` of the web standards. It fails only if the client went away. */
  fetch: (request: Request, context?: WebContext) => Promise<Response>;
  /** The path of publicUrl, such as `/analytics`, or an empty text. */
  readonly path: string;
  /** Whether Plotgres answers this path: what is below its own, and with one, two addresses below `/.well-known/`. */
  owns: (pathname: string) => boolean;
  /** Settles when Plotgres can do its work. It fails if it cannot start, for example because a setting is wrong. */
  ready: () => Promise<void>;
  /** Ends Plotgres. Requests have 8 seconds to end, and new ones get the status 503. It never fails. */
  close: () => Promise<void>;
}

/** They are found also if a bundler, or a development server, has loaded this file several times. */
const everywhere = globalThis as unknown as Record<symbol, Instances | undefined>;
type Instances = Map<string, { server: Server; settings: string }>;
const instances = Symbol.for("plotgres.instances");

/** `plotgres` with a function that starts the server, because tests have another one. */
export function create(
  options: PlotgresOptions | undefined,
  start: (data: WorkerData, runAs: RunAs) => Thread,
): Plotgres {
  const { path, publicUrl, data, runAs, isDebug, origin, installation, place } = read(options);
  const listeners: Listeners = {
    isDebug,
    log: options?.log ?? logTo(publicUrl),
    onError: options?.onError,
    waitUntil: options?.waitUntil,
  };
  const known: Instances = (everywhere[instances] ??= new Map<string, never>());
  const settings = createHash("sha256")
    .update(JSON.stringify([[...data.settings].sort(([a], [b]) => (a < b ? -1 : 1)), data.runtime, runAs]))
    .digest("base64");
  const before = known.get(installation);
  let server: Server;
  if (before !== undefined && before.server.stopped === undefined && before.settings === settings) {
    ({ server } = before);
    server.listeners = listeners;
  } else {
    void before?.server.close();
    server = new Server(() => start(data, runAs), listeners);
    known.set(installation, { server, settings });
    server.write("INFO", "Plotgres keeps its data in this database", place);
    server.debug("Plotgres answers below this path", { path: path || "/", origin });
  }
  let isAddressMissing = false;
  const answer: Plotgres["answer"] = (request, response, context = {}) => {
    answerNode(server, path, request, response, context);
  };
  return Object.assign(
    (request: NodeRequest, response: NodeResponse, next?: (error?: unknown) => void) => {
      answer(request, response, { next });
    },
    {
      path,
      answer,
      owns: (pathname: string) => isOwn(pathname, path),
      fetch: (request: Request, context: WebContext = {}) => {
        if (context.clientAddress === undefined && !isAddressMissing) {
          isAddressMissing = true;
          server.write(
            "WARN",
            "the address of the client is not known, so all clients together share the limits on wrong passwords. Pass clientAddress with each request, see docs/node.md",
          );
        }
        return answerWeb(server, path, request, context);
      },
      ready: () => server.ready,
      close: async () => {
        await server.close();
        if (known.get(installation)?.server === server) {
          known.delete(installation);
        }
      },
    },
  );
}

/** Writes to the standard error output like the program does, but the token for the first administrator so that people see it. */
const logTo = (publicUrl: string) => (entry: LogEntry) => {
  process.stderr.write(
    entry.setup_token === undefined
      ? `${JSON.stringify(entry)}\n`
      : `\nPlotgres has no administrator yet. Open ${publicUrl} and create one with this token:\n\n    ${entry.setup_token}\n\nIt is valid until it is used, or until the next start.\n\n`,
  );
};
