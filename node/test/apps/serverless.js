// Behaves like a host for functions: once nothing is asked any more, and everything has ended that waitUntil was told
// about, the process stands still. due-work.test.ts wakes it up again for the next request, as such a host does.
import { createServer } from "node:http";
import { Readable } from "node:stream";

import { plotgres } from "@plotgres/core";

let busy = 1; // Until the test knows that it has started, because it cannot ask a process that stands still.
let isKnown = false;
const begin = () => { busy++; };
const end = () => {
  if (--busy === 0 && process.env.FREEZE === "true") {
    setImmediate(() => {
      if (busy === 0) {
        process.kill(process.pid, "SIGSTOP");
      }
    });
  }
};
const until = (work) => {
  begin();
  work.finally(end);
};
const analytics = plotgres({ waitUntil: until });

createServer((request, response) => {
  begin();
  response.on("close", end);
  const controller = new AbortController();
  response.on("close", () => { controller.abort(); });
  const headers = new Headers(Object.entries(request.headers).map(([name, value]) => [name, String(value)]));
  const hasBody = request.method !== "GET" && request.method !== "HEAD";
  analytics.fetch(new Request(`http://${request.headers.host}${request.url}`, {
    method: request.method, headers, signal: controller.signal, ...(hasBody ? { body: Readable.toWeb(request), duplex: "half" } : {}),
  }), { clientAddress: request.socket.remoteAddress }).then((answer) => {
    if (answer.status === 200 && !isKnown) {
      isKnown = true;
      response.on("close", end);
    }
    response.writeHead(answer.status, [...answer.headers].flat());
    if (answer.body === null) {
      response.end();
    } else {
      Readable.fromWeb(answer.body).on("error", () => response.destroy()).pipe(response);
    }
  }, () => response.destroy());
}).listen(Number(process.env.PORT), "127.0.0.1");
