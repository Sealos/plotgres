import type { Middleware } from "koa";
import { plotgres as start, type Plotgres, type PlotgresOptions } from "@plotgres/core";

export type { LogEntry, PlotgresOptions } from "@plotgres/core";

export type PlotgresMiddleware = Middleware & Pick<Plotgres, "ready" | "close" | "path">;

/** Plotgres as a middleware: `app.use(plotgres())`. It answers what is below the path of publicUrl. Add it before body parsers. */
export function plotgres(options?: PlotgresOptions): PlotgresMiddleware {
  const { answer, path, owns, ready, close } = start(options);
  const middleware: Middleware = async (context, next) => {
    if (!owns(context.originalUrl.split("?", 1)[0] ?? "")) {
      await next();
      return;
    }
    context.respond = false;
    const { body, rawBody } = context.request as { body?: unknown; rawBody?: unknown };
    if (context.res.destroyed) {
      return; // The client left while other middleware worked.
    }
    await new Promise<void>((resolve) => {
      context.res.once("close", resolve);
      answer(context.req, context.res, {
        url: context.originalUrl,
        body: rawBody ?? body,
        // Without maxIpsCount, Koa takes the first address that the client wrote. Then Plotgres asks PLOTGRES_TRUSTED_PROXIES.
        clientAddress: context.app.proxy && context.app.maxIpsCount === 0 ? undefined : context.ip,
      });
    });
  };
  return Object.assign(middleware, { path, ready, close });
}
