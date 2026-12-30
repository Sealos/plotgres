/*
 * One request and its answer, between the server and whatever the application has: Node's own objects in node.ts, or
 * those of the web standards in web.ts.
 */
import type { Headers } from "./messages.js";
import type { AboutRequest, Server } from "./server.js";

/** The first is the start of the answer, and the last its end, after which nothing follows. */
export interface Receiver {
  head: (status: number, headers: Headers) => void;
  /** Returns whether there is room for more. If not, `Exchange.goOn` tells when there is. */
  data: (bytes: Uint8Array<ArrayBuffer>) => boolean;
  end: (failed: Refusal | undefined) => void;
}

/** The body: nothing, everything, or a function that is asked for the next part and passes it to `Exchange.give`. */
export type Body = Uint8Array<ArrayBuffer> | (() => void) | undefined;

/** An answer of this package itself, in the words of the API. */
export interface Refusal {
  status: number;
  code: string;
  message: string;
}

export interface Exchange {
  /** Passes on the next part of the body, or null at its end. */
  give: (bytes: Uint8Array<ArrayBuffer> | null) => void;
  /** The client took what it got. */
  goOn: () => void;
  /** The client went away. A query that still runs ends. */
  cancel: () => void;
}

export function exchange(
  server: Server,
  request: { method: string; url: string; base: string; headers: Headers; body: Body },
  receiver: Receiver,
): Exchange {
  let ended = false;
  // What reads leaves nothing behind once it was answered. If the client goes away before, the server needs a moment to end it.
  const onlyReads = /^(?:GET|HEAD|OPTIONS)$/.test(request.method);
  const { promise: over, resolve: end } = Promise.withResolvers<"answered" | "given up">();
  server.waitUntil(() => over.then((how) => (onlyReads && how === "answered" ? undefined : server.settled())));
  /** Bytes that the server may send once the client took enough. */
  let owed = 0;
  const { method, url, base, headers, body } = request;
  server.debug("the application passed a request on", { method, path: beginningOf(url, base) });
  const answer = (message: AboutRequest) => {
    if (ended) {
      return;
    }
    switch (message.type) {
      case "more":
        if (typeof body === "function") {
          body();
        }
        break;
      case "head":
        receiver.head(message.status, message.headers);
        break;
      case "data":
        owed += message.bytes.length;
        if (receiver.data(message.bytes)) {
          goOn();
        }
        break;
      case "end":
        ended = true;
        end("answered");
        receiver.end(
          message.error === null
            ? undefined
            : (whyNot(server) ?? {
                status: 502,
                code: "no_answer",
                message: "Plotgres did not answer. The log of the application can say why.",
              }),
        );
    }
  };
  const goOn = () => {
    if (owed > 0 && !ended) {
      server.send({ type: "taken", id, size: owed });
    }
    owed = 0;
  };
  const id = server.request({ method, url, headers, body: typeof body === "function" || (body ?? false) }, answer);
  return {
    goOn,
    give(bytes) {
      if (!ended) {
        server.send({ type: "body", id, bytes });
      }
    },
    cancel() {
      if (!ended) {
        ended = true;
        end("given up");
        server.send({ type: "cancel", id });
      }
    },
  };
}

/**
 * Where a request goes, for the log. An address can have a secret, for example that for events, and there are many ways to
 * write one. So this has only the beginning, and only if it looks like the names that Plotgres gives.
 */
function beginningOf(url: string, base: string): string {
  const [path = ""] = url.split("?", 1);
  if (path === base || path === `${base}/` || addressesBelow(base).includes(path)) {
    return path;
  }
  const [known = ""] = /^\/(?:api\/)?[a-z-]{1,24}(?=\/|$)/.exec(path.slice(base.length)) ?? [];
  return base + known + (path === base + known ? "" : "/...");
}

/** Why the server cannot answer now. */
export function whyNot(server: Server): Refusal | undefined {
  switch (server.stopped) {
    case undefined:
      return undefined;
    case "closed":
      return { status: 503, code: "stopping", message: "Plotgres is stopping. Try again in a moment." };
    case "failed":
      return {
        status: 503,
        code: "stopped",
        message: "Plotgres stopped. The log of the application says why. It starts again with the application.",
      };
  }
}

/** What is about one connection, and not about the request. Node answers `expect` itself. */
const ofConnection = new Set([
  "connection",
  "keep-alive",
  "proxy-connection",
  "te",
  "trailer",
  "transfer-encoding",
  "upgrade",
  "expect",
  "http2-settings",
]);

/**
 * The headers for the server. It believes X-Forwarded-For only as far as PLOTGRES_TRUSTED_PROXIES says, so the address
 * of the client is added to it as a proxy does. Without an address, the header is left out: nobody could tell whether
 * something in it is true.
 */
export function headersFor(
  pairs: Iterable<readonly [name: string, value: string]>,
  clientAddress: string | undefined,
): Headers {
  const headers: Headers = [];
  const forwarded: string[] = [];
  for (const [name, value] of pairs) {
    const lower = name.toLowerCase();
    if (lower === "x-forwarded-for") {
      forwarded.push(value);
    } else if (!lower.startsWith(":") && !ofConnection.has(lower)) {
      // HTTP/2 has the method and the path there.
      headers.push([name, value]);
    }
  }
  if (clientAddress !== undefined) {
    headers.push(["X-Forwarded-For", [...forwarded, clientAddress].join(", ")]);
  }
  return headers;
}

/** Whether the first path is the second one, or below it. */
export const isBelow = (path: string, base: string) => path === base || path.startsWith(`${base}/`);

/**
 * The addresses of Plotgres. Below a path, two are at the root of the host all the same, because the standards for
 * applications that sign in at the MCP server put them there: see docs/adr/0063-below-a-path.md.
 */
export const addressesBelow = (base: string): string[] =>
  base === ""
    ? []
    : [`/.well-known/oauth-protected-resource${base}/api/mcp`, `/.well-known/oauth-authorization-server${base}`];

export const isOwn = (path: string, base: string) => isBelow(path, base) || addressesBelow(base).includes(path);

/**
 * The bytes of a body that something has read and parsed before, or undefined if they cannot be known for sure. What
 * browsers send comes back exactly. Other programs can write the same JSON in another way, or numbers that JavaScript
 * changes, and then nobody should guess.
 */
export function restore(
  parsed: unknown,
  type: string,
  length: number | undefined,
): Uint8Array<ArrayBuffer> | undefined {
  if (parsed instanceof Uint8Array) {
    return new Uint8Array(parsed);
  }
  if (typeof parsed === "string") {
    return sized(parsed, length);
  }
  if (typeof parsed !== "object" || parsed === null) {
    return undefined;
  }
  if (/^application\/json\b/i.test(type)) {
    return hasOnlyExactNumbers(parsed) ? sized(JSON.stringify(parsed), length) : undefined;
  }
  if (
    /^application\/x-www-form-urlencoded\b/i.test(type) &&
    Object.values(parsed).every((value) => typeof value === "string")
  ) {
    return sized(new URLSearchParams(parsed as Record<string, string>).toString(), length);
  }
  return undefined;
}

const hasOnlyExactNumbers = (value: unknown): boolean =>
  typeof value === "number"
    ? Math.abs(value) <= Number.MAX_SAFE_INTEGER
    : typeof value !== "object" || value === null || Object.values(value).every(hasOnlyExactNumbers);

function sized(text: string, length: number | undefined): Uint8Array<ArrayBuffer> | undefined {
  const bytes = new TextEncoder().encode(text);
  return length === undefined || bytes.length === length ? bytes : undefined;
}

export const bodyWasRead: Refusal = {
  status: 500,
  code: "body_was_read",
  message:
    "Something in this application read the body of the request before Plotgres could, for example express.json(). Add Plotgres before it.",
};
