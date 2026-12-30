import type { Context, MiddlewareHandler } from "hono";
import { plotgres as start, type Plotgres, type PlotgresOptions as Options } from "@plotgres/core";

export type { LogEntry } from "@plotgres/core";

export interface PlotgresOptions extends Options {
  /**
   * The address of the client. With @hono/node-server it is that of the connection. Behind a proxy, name that in
   * PLOTGRES_TRUSTED_PROXIES. Elsewhere, or if you know better, say here where it is.
   */
  clientAddress?: ((context: Context) => string | undefined) | undefined;
}

export type PlotgresMiddleware = MiddlewareHandler & Pick<Plotgres, "ready" | "close" | "path">;

/** Plotgres as a middleware: `app.use(plotgres())`. It answers what is below the path of publicUrl. Add it before compress(). */
export function plotgres({ clientAddress = ofConnection, ...options }: PlotgresOptions = {}): PlotgresMiddleware {
  const { fetch, path, owns, ready, close } = start(options);
  const middleware: MiddlewareHandler = async (context, next) => {
    if (!owns(new URL(context.req.url).pathname)) {
      // The whole address, also if the middleware is in a part of the application.
      await next();
      return undefined;
    }
    return fetch(context.req.raw, { clientAddress: clientAddress(context) });
  };
  return Object.assign(middleware, { path, ready, close });
}

/** What @hono/node-server gives. */
const ofConnection = ({ env }: Context) =>
  (env as { incoming?: { socket?: { remoteAddress?: string } } } | undefined)?.incoming?.socket?.remoteAddress;
