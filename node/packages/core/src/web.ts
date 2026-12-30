/* Answers requests with the objects of the web standards, which Hono, Next.js, SvelteKit and many others have. */
import { type Body, bodyWasRead, exchange, headersFor, isOwn, type Refusal, whyNot } from "./exchange.js";
import type { Server } from "./server.js";

/** What a `Request` does not say. */
export interface WebContext {
  /**
   * The address of the client. The limits on wrong passwords count by it, and the history shows it. Take it from the
   * connection, or from a header only if your own proxy always replaces that.
   */
  clientAddress?: string | undefined;
  /** For a framework that drops the header `Content-Encoding` of an answer, such as Next.js, so that nobody could read it. */
  uncompressed?: boolean | undefined;
}

function refuse(request: Request, { status, code, message }: Refusal): Response {
  const isPage = request.headers.get("sec-fetch-dest") === "document";
  return new Response(isPage ? `${message}\n` : JSON.stringify({ error: { code, message } }), {
    status,
    headers: { "Content-Type": isPage ? "text/plain; charset=utf-8" : "application/json", "Cache-Control": "no-store" },
  });
}

/** Bytes that wait for the client before the server has to wait too. */
const mostWaiting = 64 << 10;

const mostToSkip = 64 << 20;
const mostTimeToSkip = 5000;

/**
 * Reads the rest of a body that the server refused, and drops it. Otherwise it would stay before the next request on the
 * same connection. Whoever sends without an end is cut off. Without effect if everything was read.
 */
async function skip(reader: ReadableStreamDefaultReader<Uint8Array>) {
  const timer = setTimeout(() => {
    reader.cancel().catch(() => undefined);
  }, mostTimeToSkip);
  try {
    for (let skipped = 0; ;) {
      const { done, value } = await reader.read();
      if (done) {
        return;
      }
      skipped += value.length;
      if (skipped > mostToSkip) {
        await reader.cancel();
        return;
      }
    }
  } finally {
    clearTimeout(timer);
  }
}

export function answerWeb(server: Server, base: string, request: Request, context: WebContext): Promise<Response> {
  const address = new URL(request.url);
  if (!isOwn(address.pathname, base)) {
    return Promise.resolve(
      refuse(request, {
        status: 404,
        code: "wrong_path",
        message: `This request is for ${address.pathname}, but the publicUrl of Plotgres has the path ${base}. Pass requests on with their whole address, and only those below this path.`,
      }),
    );
  }
  const refusal = whyNot(server) ?? (request.bodyUsed ? bodyWasRead : undefined);
  if (refusal !== undefined) {
    return Promise.resolve(refuse(request, refusal));
  }
  if (request.signal.aborted) {
    return Promise.reject(request.signal.reason as Error);
  }

  const reader = (request.body as ReadableStream<Uint8Array> | null)?.getReader();
  const body: Body =
    reader &&
    (() => {
      reader.read().then(
        ({ done, value }) => {
          if (done) {
            one.give(null);
          } else if (value.length > 0) {
            one.give(new Uint8Array(value));
          } else {
            (body as () => void)();
          }
        },
        (error: unknown) => {
          giveUp(error as Error);
        },
      );
    });
  const headers = headersFor(request.headers, context.clientAddress).filter(
    ([name]) => !context.uncompressed || name.toLowerCase() !== "accept-encoding",
  );
  if (!request.headers.has("host")) {
    headers.push(["Host", address.host]);
  }

  const { promise, resolve, reject } = Promise.withResolvers<Response>();
  let stream: ReadableStreamDefaultController<Uint8Array> | undefined;
  /** The client went away, or its body ended with an error. */
  const giveUp = (reason: Error) => {
    one.cancel();
    done();
    reject(reason); // Without effect if the answer began.
    stream?.error(reason);
  };
  const abort = () => {
    giveUp(request.signal.reason as Error);
  };
  const done = (isAnswered = false) => {
    request.signal.removeEventListener("abort", abort);
    if (reader !== undefined) {
      void (isAnswered ? skip(reader) : reader.cancel()).catch(() => undefined);
    }
  };
  const one = exchange(
    server,
    { method: request.method, url: address.pathname + address.search, base, headers, body },
    {
      head(status, answered) {
        const received = new Headers();
        for (const [name, value] of answered) {
          if (!/^(?:connection|keep-alive|transfer-encoding)$/i.test(name)) {
            received.append(name, value);
          }
        }
        const empty = request.method === "HEAD" || status === 204 || status === 205 || status === 304;
        resolve(
          new Response(
            empty
              ? null
              : new ReadableStream<Uint8Array>(
                  {
                    start(controller) {
                      stream = controller;
                    },
                    pull() {
                      one.goOn();
                    },
                    cancel() {
                      stream = undefined;
                      one.cancel();
                      done();
                    },
                  },
                  { highWaterMark: mostWaiting, size: (part) => part.length },
                ),
            { status, headers: received },
          ),
        );
      },
      data(bytes) {
        stream?.enqueue(bytes);
        return stream === undefined || (stream.desiredSize ?? 0) > 0;
      },
      end(failed) {
        done(true);
        if (failed === undefined) {
          stream?.close();
        } else {
          resolve(refuse(request, failed)); // Without effect if the answer began.
          stream?.error(new Error(failed.message));
        }
      },
    },
  );
  request.signal.addEventListener("abort", abort, { once: true });
  return promise;
}
