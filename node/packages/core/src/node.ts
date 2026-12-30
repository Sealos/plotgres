/* Answers requests with the objects of node:http, which Express, Connect, Fastify, Koa and NestJS have too. */
import type { IncomingMessage, ServerResponse } from "node:http";
import type { Http2ServerRequest, Http2ServerResponse } from "node:http2";

import {
  type Body,
  bodyWasRead,
  exchange,
  headersFor,
  isBelow,
  isOwn,
  type Refusal,
  restore,
  whyNot,
} from "./exchange.js";
import type { Server } from "./server.js";

/** What Express and Connect add to a request. */
interface Mounted {
  /** The address before Express took the path off below which the handler is. */
  originalUrl?: string | undefined;
  baseUrl?: string | undefined;
  /** What body parsers leave. */
  body?: unknown;
  rawBody?: unknown;
}

export type NodeRequest = (IncomingMessage | Http2ServerRequest) & Mounted;
export type NodeResponse = ServerResponse | Http2ServerResponse;

/** What a framework knows better than Node. */
export interface NodeContext {
  /** Lets the application go on with a request that is not for Plotgres. Without it, that gets the status 404. */
  next?: ((error?: unknown) => void) | undefined;
  /** The address of the client, if the framework knows it from its own list of proxies. Otherwise it is that of the connection. */
  clientAddress?: string | undefined;
  /** The whole address of the request, from its path on. */
  url?: string | undefined;
  /** What a body parser made of the body, if one has read it. */
  body?: unknown;
}

/** For answers. HTTP/1 also gets `Connection: close`, with which the server ends a body that it did not want. */
const notInHTTP2 = new Set(["connection", "keep-alive", "transfer-encoding"]);

function refuse(request: NodeRequest, response: ServerResponse, { status, code, message }: Refusal) {
  if (response.headersSent) {
    response.destroy(); // So that nobody takes a part for all of it.
    return;
  }
  const isPage = request.headers["sec-fetch-dest"] === "document";
  response.writeHead(status, {
    "Content-Type": isPage ? "text/plain; charset=utf-8" : "application/json",
    "Cache-Control": "no-store",
  });
  response.end(isPage ? `${message}\n` : JSON.stringify({ error: { code, message } }));
}

function* pairs({ rawHeaders }: NodeRequest): Generator<[string, string]> {
  for (let i = 0; i + 1 < rawHeaders.length; i += 2) {
    yield [rawHeaders[i] ?? "", rawHeaders[i + 1] ?? ""];
  }
}

const hasBody = (request: NodeRequest) =>
  request.headers["transfer-encoding"] !== undefined ||
  Number(request.headers["content-length"] ?? 0) > 0 ||
  ("stream" in request && !request.stream.endAfterHeaders);

function alreadyRead(request: NodeRequest, parsed: unknown): Uint8Array<ArrayBuffer> | undefined {
  if (request.headers["content-encoding"] !== undefined) {
    return undefined; // Body parsers unpack it.
  }
  const length = request.headers["content-length"];
  const known = [request.rawBody, parsed, request.body].find((body) => body !== undefined);
  return restore(known, request.headers["content-type"] ?? "", length === undefined ? undefined : Number(length));
}

export function answerNode(server: Server, base: string, request: NodeRequest, to: NodeResponse, context: NodeContext) {
  const response = to as ServerResponse; // That of HTTP/2 has the same methods.
  if (response.destroyed) {
    return; // The client left while other middleware worked, so nothing would tell of it any more.
  }
  const local = request.url ?? "/";
  const url = context.url ?? request.originalUrl ?? local;
  const path = url.split("?", 1)[0] ?? "";
  // What Express or Connect took off the address, which they compare without regard to case.
  const mount =
    request.baseUrl ?? (url.length > local.length && url.endsWith(local) ? url.slice(0, -local.length) : "");
  if (!isBelow(`${base}/`.toLowerCase(), mount.toLowerCase())) {
    refuse(request, response, {
      status: 500,
      code: "wrong_path",
      message: `This application has Plotgres below the path ${mount}, but its publicUrl has ${base === "" ? "no path" : `the path ${base}`}. The two have to be the same.`,
    });
    return;
  }
  if (!isOwn(path, base)) {
    if (context.next === undefined) {
      refuse(request, response, {
        status: 404,
        code: "not_found",
        message: `There is nothing at this address. Plotgres has the path ${base}.`,
      });
    } else {
      context.next();
    }
    return;
  }
  const refusal = whyNot(server);
  if (refusal !== undefined) {
    refuse(request, response, refusal);
    return;
  }

  let body: Body;
  /** Whether the server waits for the next part, and whether there is none any more. The end can come before it is asked for. */
  let isAsked = false;
  let isRead = false;
  if (hasBody(request)) {
    if (request.readableDidRead || request.readableEnded) {
      body = alreadyRead(request, context.body);
      if (body === undefined) {
        refuse(request, response, bodyWasRead);
        return;
      }
    } else {
      body = () => {
        if (isRead) {
          one.give(null);
        } else {
          isAsked = true;
          request.resume();
        }
      };
    }
  }

  // Without an address it is a Unix socket, so someone on this machine.
  const headers = headersFor(pairs(request), context.clientAddress ?? request.socket.remoteAddress ?? "127.0.0.1");
  if ("authority" in request && request.headers.host === undefined) {
    headers.push(["Host", request.authority]);
  }
  const one = exchange(
    server,
    { method: request.method ?? "GET", url, base, headers, body },
    {
      head(status, answered) {
        if (response.headersSent) {
          // By something else in the application.
          one.cancel();
          response.destroy();
          return;
        }
        const values = new Map<string, string[]>();
        // Cookies that other middleware has set before stay. Of any other header there is only one, which is that of Plotgres.
        const cookies = [response.getHeader("Set-Cookie") ?? []].flat().map(String);
        for (const [name, value] of answered) {
          if (request.httpVersionMajor < 2 || !notInHTTP2.has(name.toLowerCase())) {
            values.set(name, [...(values.get(name) ?? []), value]);
          }
        }
        for (const [name, own] of values) {
          const all = name.toLowerCase() === "set-cookie" ? [...cookies, ...own] : own;
          response.setHeader(name, all.length === 1 ? (all[0] ?? "") : all);
        }
        response.writeHead(status);
        response.flushHeaders();
      },
      data: (bytes) => response.write(bytes),
      end(failed) {
        if (failed === undefined) {
          response.end();
        } else {
          refuse(request, response, failed);
        }
      },
    },
  );
  response.on("drain", one.goOn);
  response.on("close", one.cancel);
  response.on("error", () => undefined); // The client went away, which "close" says too.
  if (typeof body === "function") {
    // One part at a time, when the server wants it.
    request.pause();
    const pass = (chunk: Uint8Array) => {
      request.pause();
      isAsked = false;
      one.give(new Uint8Array(chunk)); // What Node reads can be a view of memory that it shares.
    };
    request.on("data", pass);
    // The server answers before it has read everything if it refuses the body. The rest has to go, or the next request on
    // this connection would wait behind it. Node does the same, but not in every case if somebody began to read.
    response.on("finish", () => {
      if (!isRead) {
        request.off("data", pass);
        request.resume();
      }
    });
    request.on("end", () => {
      isRead = true;
      if (isAsked) {
        one.give(null);
      }
    });
    request.on("error", () => undefined); // As above.
  }
}
