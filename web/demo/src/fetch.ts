import type { FromServer, ToServer } from "./messages";

interface Waiting {
  onHead: (response: Response) => void;
  onError: (error: unknown) => void;
  body: ReadableStreamDefaultController<Uint8Array<ArrayBuffer>> | undefined;
}

const forServer = /^\/(?:api\/|readyz$|healthz$)/;
/** Answers with these have no body, and a Response refuses one. */
const withoutBody = [204, 304];

/** Makes `fetch` send what is for the server of Plotgres to the worker that runs it. */
export function redirectFetch(server: Worker) {
  const browserFetch = window.fetch.bind(window);
  const waiting = new Map<number, Waiting>();
  const send = (message: ToServer) => {
    server.postMessage(message);
  };
  let last = 0;

  server.addEventListener("message", ({ data }: MessageEvent<FromServer>) => {
    if (data.type !== "head" && data.type !== "data" && data.type !== "end") {
      return;
    }
    const request = waiting.get(data.id);
    if (request === undefined) {
      return; // It was given up.
    }
    if (data.type === "head") {
      const body = new ReadableStream<Uint8Array<ArrayBuffer>>({
        start: (controller) => {
          request.body = controller;
        },
        cancel: () => {
          waiting.delete(data.id);
          send({ type: "cancel", id: data.id });
        },
      });
      const { status, headers } = data;
      request.onHead(
        new Response(withoutBody.includes(status) ? null : body, {
          status,
          headers: headers.map(([name, value]): [string, string] => [name, value]),
        }),
      );
    } else if (data.type === "data") {
      request.body?.enqueue(data.bytes);
    } else {
      waiting.delete(data.id);
      if (data.error === null) {
        request.body?.close();
      } else {
        request.onError(new TypeError(data.error));
      }
    }
  });

  window.fetch = async (input, init) => {
    const request = new Request(input, init);
    const { origin, pathname, search } = new URL(request.url);
    if (origin !== window.location.origin || !forServer.test(pathname)) {
      return browserFetch(input, init);
    }
    const body = request.body === null && request.method === "GET" ? null : new Uint8Array(await request.arrayBuffer());
    const { signal } = request;
    signal.throwIfAborted();
    const id = ++last;
    return new Promise((resolve, reject) => {
      const entry: Waiting = {
        body: undefined,
        onHead: resolve,
        onError: (error) => {
          // The reason of the signal, as fetch does it.
          // oxlint-disable-next-line typescript/prefer-promise-reject-errors
          reject(error);
          entry.body?.error(error);
        },
      };
      waiting.set(id, entry);
      signal.addEventListener("abort", () => {
        if (waiting.delete(id)) {
          entry.onError(signal.reason);
          send({ type: "cancel", id });
        }
      });
      send({
        type: "request",
        id,
        method: request.method,
        path: pathname + search,
        headers: [...request.headers],
        body,
      });
    });
  };
}
