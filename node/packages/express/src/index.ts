import type { Request, RequestHandler } from "express";
import { plotgres as start, type Plotgres, type PlotgresOptions } from "@plotgres/core";

export type { LogEntry, PlotgresOptions } from "@plotgres/core";

export type PlotgresMiddleware = RequestHandler & Pick<Plotgres, "ready" | "close" | "path">;

/**
 * Plotgres as a middleware: `app.use(plotgres())`. It answers what is below the path of publicUrl. Add it before body
 * parsers, helmet and compression.
 * The setting "trust proxy" of the application decides about the address of the client, if it names proxies.
 */
export function plotgres(options?: PlotgresOptions): PlotgresMiddleware {
  const { answer, path, ready, close } = start(options);
  const middleware: RequestHandler = (request, response, next) => {
    answer(request, response, { next, clientAddress: clientOf(request) });
  };
  return Object.assign(middleware, { path, ready, close });
}

/** With `true`, Express believes whatever the client wrote, so then Plotgres asks PLOTGRES_TRUSTED_PROXIES. */
const clientOf = (request: Request): string | undefined =>
  request.app.get("trust proxy") === true ? undefined : request.ip;
