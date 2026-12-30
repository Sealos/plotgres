import type { FastifyPluginAsync, HTTPMethods } from "fastify";
import { plotgres as start, type Plotgres, type PlotgresOptions } from "@plotgres/core";

export type { LogEntry, PlotgresOptions } from "@plotgres/core";

const methods: HTTPMethods[] = ["DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"];

/**
 * Plotgres as a plugin: `app.register(plotgres, options)`. The routes are below the path of publicUrl. If you give a
 * prefix, it has to be the same. Fastify closes Plotgres, but does not wait for it at the start: a plugin has 10 seconds,
 * and a new version can need longer for its tables.
 */
export const plotgres: FastifyPluginAsync<PlotgresOptions> = async (app, options) => {
  const { prefix } = app;
  const { answer, path, close }: Plotgres = start(options);
  app.addHook("onClose", close);
  if (prefix !== "" && prefix !== path) {
    await close();
    throw new Error(
      `Plotgres is registered with the prefix ${prefix}, but its publicUrl has ${path === "" ? "no path" : `the path ${path}`}. The two have to be the same.`,
    );
  }
  // Only in the scope of this plugin: the server reads the body itself.
  app.removeAllContentTypeParsers();
  app.addContentTypeParser("*", (_request, _body, done) => {
    done(null);
  });
  const below = prefix === "" ? path : "";
  // Two addresses are at the root of the host, see `owns` in @plotgres/core. A prefix keeps the plugin from adding them.
  const outside =
    prefix === "" && path !== ""
      ? [`/.well-known/oauth-protected-resource${path}/api/mcp`, `/.well-known/oauth-authorization-server${path}`]
      : [];
  for (const url of new Set([below || "/", `${below}/*`, ...outside])) {
    app.route({
      method: methods,
      url,
      handler: (request, reply) => {
        reply.hijack();
        // Not request.ip: Fastify does not say whether it trusts everybody, and then a client could write any address there.
        answer(request.raw, reply.raw);
      },
    });
  }
};
