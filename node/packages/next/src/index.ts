import { after } from "next/server.js";
import { plotgres as start, type Plotgres, type PlotgresOptions as Options } from "@plotgres/core";

export type { LogEntry } from "@plotgres/core";

export interface PlotgresOptions extends Options {
  /**
   * The address of the client, which Next.js does not tell. Read it from a header only if your own proxy, or the host,
   * always replaces that. Without it, all clients together share the limits on wrong passwords.
   */
  clientAddress?: ((request: Request) => string | undefined) | undefined;
}

type RouteHandler = (request: Request) => Promise<Response>;
type Method = "GET" | "HEAD" | "POST" | "PUT" | "PATCH" | "DELETE" | "OPTIONS";

export type PlotgresRoutes = Record<Method, RouteHandler> & Pick<Plotgres, "ready" | "close">;

/**
 * Plotgres as route handlers, for the file `app/analytics/[[...path]]/route.ts`, whose folder is the path of publicUrl:
 * `export const { GET, HEAD, POST, PUT, PATCH, DELETE, OPTIONS } = plotgres()`.
 *
 * It starts with the first request, because `next build` loads the file too, where there is no database.
 */
export function plotgres({ clientAddress, waitUntil = afterAnswer, ...options }: PlotgresOptions = {}): PlotgresRoutes {
  let started: Plotgres | undefined;
  const get = () => (started ??= start({ ...options, waitUntil }));
  const answer: RouteHandler = (request) =>
    get().fetch(request, { clientAddress: clientAddress?.(request), uncompressed: true });
  return {
    GET: answer,
    HEAD: answer,
    POST: answer,
    PUT: answer,
    PATCH: answer,
    DELETE: answer,
    OPTIONS: answer,
    ready: async () => get().ready(),
    close: async () => started?.close(),
  };
}

/** Next.js tells it to the host, such as Vercel, which then does not stop the process before. */
const afterAnswer = (work: Promise<unknown>) => {
  after(() => work);
};
