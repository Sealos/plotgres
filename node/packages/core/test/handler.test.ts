/* The handler with a made-up worker, for what a real server does too seldom. scripts/test-node.sh tests the rest. */
import assert from "node:assert/strict";
import { EventEmitter, once } from "node:events";
import { createServer, request as httpRequest, type RequestListener, type Server } from "node:http";
import { createServer as createHTTP2Server, connect } from "node:http2";
import { connect as connectSocket } from "node:net";
import { afterEach, test } from "node:test";

import { create } from "../lib/create.js";
import { restore } from "../lib/exchange.js";
import type { FromWorker, ToWorker, WorkerData } from "../lib/messages.js";
import type { LogEntry } from "../lib/options.js";

type SentRequest = Extract<ToWorker, { type: "request" }>;

class FakeWorker extends EventEmitter {
  readonly sent: ToWorker[] = [];
  terminated = false;
  data: WorkerData | undefined;
  /** Answers a request. Without one, nothing happens. */
  answer: ((message: SentRequest) => void) | undefined;

  postMessage(message: ToWorker) {
    this.sent.push(message);
    if (message.type === "request") {
      setImmediate(() => {
        this.answer?.(message);
      }); // Nothing from another thread comes at once.
    } else if (message.type === "stop") {
      setImmediate(() => {
        this.say({ type: "stopped", code: 0 });
      });
    }
    this.emit("sent", message);
  }

  say(message: FromWorker) {
    this.emit("message", message);
  }

  terminate() {
    this.terminated = true;
    return Promise.resolve(0);
  }

  /** The next message of this kind, or one that is there. */
  async next<T extends ToWorker["type"]>(type: T): Promise<Extract<ToWorker, { type: T }>> {
    for (;;) {
      const index = this.sent.findIndex((message) => message.type === type);
      if (index >= 0) {
        return this.sent.splice(index, 1)[0] as Extract<ToWorker, { type: T }>;
      }
      await once(this, "sent");
    }
  }
}

let count = 0;
function start(publicUrl = "http://localhost", more: object = {}, isReady = true) {
  const worker = new FakeWorker();
  const log: LogEntry[] = [];
  const errors: Error[] = [];
  const handler = create(
    {
      databaseUrl: `postgres://db/test${String(++count)}`,
      encryptionKey: "key",
      publicUrl,
      log: (entry) => log.push(entry),
      onError: (error) => errors.push(error),
      ...more,
    },
    (data) => Object.assign(worker, { data }),
  );
  if (isReady) {
    worker.say({ type: "ready" });
  }
  return { worker, handler, log, errors };
}

const servers: { close: () => unknown }[] = [];
afterEach(() => {
  for (const server of servers.splice(0)) {
    server.close();
  }
});
async function serve(listener: RequestListener): Promise<string> {
  const server: Server = createServer(listener).listen(0, "127.0.0.1");
  servers.push({
    close: () => {
      server.close();
      server.closeAllConnections();
    },
  });
  await once(server, "listening");
  return `http://127.0.0.1:${String((server.address() as { port: number }).port)}`;
}
const bytes = (text: string) => new TextEncoder().encode(text);
const hello =
  (worker: FakeWorker) =>
  ({ id }: SentRequest) => {
    worker.say({
      type: "head",
      id,
      status: 200,
      headers: [
        ["Set-Cookie", "a=1"],
        ["Set-Cookie", "b=2"],
        ["Content-Type", "text/plain"],
      ],
    });
    worker.say({ type: "data", id, bytes: bytes("hello") });
    worker.say({ type: "end", id, error: null });
  };

test("passes a request on, and its answer back", async () => {
  const { worker, handler } = start();
  worker.answer = hello(worker);
  const origin = await serve(handler);
  const response = await fetch(`${origin}/a/b?c=%20d`, {
    headers: { "X-Forwarded-For": "203.0.113.1", TE: "trailers" },
  });
  assert.equal(await response.text(), "hello");
  assert.deepEqual(response.headers.getSetCookie(), ["a=1", "b=2"]);
  const { url, method, headers, body } = await worker.next("request");
  assert.deepEqual([url, method, body], ["/a/b?c=%20d", "GET", false]);
  const names = Object.fromEntries(headers.map(([name, value]) => [name.toLowerCase(), value]));
  assert.equal(names["x-forwarded-for"], "203.0.113.1, 127.0.0.1");
  assert.equal(names.host, new URL(origin).host);
  assert.ok(!("connection" in names) && !("te" in names));
});

test("reads the body only as fast as the server wants it", async () => {
  const { worker, handler } = start();
  const origin = await serve(handler);
  const answer = fetch(origin, { method: "POST", body: "x".repeat(1_000_000) });
  const { id, body } = await worker.next("request");
  assert.equal(body, true);
  await new Promise((resolve) => setTimeout(resolve, 50));
  assert.ok(!worker.sent.some(({ type }) => type === "body"), "it came before anybody asked");
  let received = 0;
  for (;;) {
    worker.say({ type: "more", id });
    const { bytes: part } = await worker.next("body");
    if (part === null) {
      break;
    }
    assert.equal(worker.sent.filter(({ type }) => type === "body").length, 0, "there was more than one part");
    received += part.length;
  }
  assert.equal(received, 1_000_000);
  worker.say({ type: "head", id, status: 204, headers: [] });
  worker.say({ type: "end", id, error: null });
  assert.equal((await answer).status, 204);
});

for (const form of ["node", "web"] as const) {
  test(`lets the server wait for a slow client: ${form}`, async () => {
    const { worker, handler } = start();
    let taken = 0;
    worker.on("sent", (message: ToWorker) => {
      taken += message.type === "taken" ? message.size : 0;
    });
    const send = (id: number) => {
      worker.say({ type: "data", id, bytes: new Uint8Array(65_536) });
    };
    if (form === "node") {
      const request = httpRequest(await serve(handler)).end();
      const { id } = await worker.next("request");
      worker.say({ type: "head", id, status: 200, headers: [] });
      const [response] = (await once(request, "response")) as [import("node:http").IncomingMessage];
      response.pause();
      for (let i = 0; i < 200; i++) {
        send(id);
      }
      await new Promise((resolve) => setTimeout(resolve, 100));
      assert.ok(taken < 200 * 65_536, "the client took everything");
      response.resume();
      worker.say({ type: "end", id, error: null });
      await once(response, "end");
    } else {
      const answer = handler.fetch(new Request("http://localhost/"), { clientAddress: "198.51.100.1" });
      const { id } = await worker.next("request");
      worker.say({ type: "head", id, status: 200, headers: [] });
      const reader = ((await answer).body as ReadableStream<Uint8Array>).getReader();
      for (let i = 0; i < 4; i++) {
        send(id);
      }
      await new Promise((resolve) => setTimeout(resolve, 20));
      assert.ok(taken < 4 * 65_536, "it takes what nobody read");
      for (let i = 0; i < 4; i++) {
        await reader.read();
      }
      await new Promise((resolve) => setTimeout(resolve, 20));
      assert.equal(taken, 4 * 65_536);
      await reader.cancel();
      assert.equal((await worker.next("cancel")).id, id);
    }
  });
}

test("cancels when the client goes away", async () => {
  const { worker, handler } = start();
  const origin = await serve(handler);
  const controller = new AbortController();
  const answer = fetch(origin, { signal: controller.signal });
  const { id } = await worker.next("request");
  controller.abort();
  await assert.rejects(answer);
  assert.equal((await worker.next("cancel")).id, id);

  const another = new AbortController();
  const direct = handler.fetch(new Request("http://localhost/", { signal: another.signal }));
  const { id: second } = await worker.next("request");
  another.abort();
  await assert.rejects(direct, { name: "AbortError" });
  assert.equal((await worker.next("cancel")).id, second);
});

test("answers with the objects of the web", async () => {
  const { worker, handler, log } = start("https://example.com/analytics");
  worker.answer = hello(worker);
  const response = await handler.fetch(
    new Request("https://example.com/analytics/x?y=1", {
      method: "POST",
      body: "text",
      headers: { "X-Forwarded-For": "203.0.113.1" },
    }),
    { clientAddress: "198.51.100.1" },
  );
  assert.equal(await response.text(), "hello");
  assert.deepEqual(response.headers.getSetCookie(), ["a=1", "b=2"]);
  const { url, headers, body } = await worker.next("request");
  assert.deepEqual([url, body], ["/analytics/x?y=1", true]);
  assert.deepEqual(
    headers.filter(([name]) => /^(host|x-forwarded-for)$/i.test(name)),
    [
      ["X-Forwarded-For", "203.0.113.1, 198.51.100.1"],
      ["Host", "example.com"],
    ],
  );
  assert.equal(log.filter(({ level }) => level === "WARN").length, 0);

  // Nobody can tell whether what a header says is true.
  await handler.fetch(new Request("https://example.com/analytics", { headers: { "X-Forwarded-For": "203.0.113.1" } }));
  assert.ok(!(await worker.next("request")).headers.some(([name]) => /forwarded/i.test(name)));
  await handler.fetch(new Request("https://example.com/analytics"));
  assert.equal(log.filter(({ msg }) => msg.startsWith("the address of the client is not known")).length, 1);

  const elsewhere = await handler.fetch(new Request("https://example.com/api/session"));
  assert.equal(elsewhere.status, 404);
  assert.match(
    await elsewhere.text(),
    /This request is for \/api\/session, but the publicUrl of Plotgres has the path \/analytics/,
  );
});

test("answers without a body have none", async () => {
  const { worker, handler } = start();
  for (const [method, status] of [
    ["HEAD", 200],
    ["GET", 304],
    ["GET", 204],
  ] as const) {
    worker.answer = ({ id }) => {
      worker.say({ type: "head", id, status, headers: [["Content-Length", "5"]] });
      worker.say({ type: "end", id, error: null });
    };
    assert.equal((await handler.fetch(new Request("http://localhost/", { method }))).body, null);
    assert.equal(await (await fetch(await serve(handler), { method })).text(), "");
  }
});

test("needs the path of publicUrl", async () => {
  const { worker, handler } = start("https://example.com/analytics/");
  worker.answer = hello(worker);
  assert.equal(handler.path, "/analytics");
  let others = 0;
  const origin = await serve((request, response) => {
    // What Express does with app.use("/other", ...) or app.use("/Analytics", ...).
    const mount = /^\/(?:other|analytics)(?=\/)/i.exec(request.url ?? "")?.[0] ?? "";
    const mounted = Object.assign(request, {
      originalUrl: request.url,
      baseUrl: mount,
      url: request.url?.slice(mount.length),
    });
    handler(mounted, response, () => {
      others++;
      response.end("other");
    });
  });
  const ask = async (path: string) => (await fetch(origin + path)).text();
  assert.equal(await ask("/analytics/x"), "hello");
  assert.equal(await ask("/analytics"), "hello");
  assert.equal(await ask("/Analytics/x"), "other");
  assert.equal(await ask("/analyticsx"), "other");
  assert.match(
    await ask("/other/x"),
    /has Plotgres below the path \/other, but its publicUrl has the path \/analytics/,
  );
  assert.equal(others, 2);
  assert.equal((await fetch(await serve(handler))).status, 404); // Without next.
});

test("takes a body that was read before only if it is certain", async () => {
  const json = "application/json; charset=utf-8";
  const text = (value: unknown, type: string, length?: number) => {
    const got = restore(value, type, length);
    return got && new TextDecoder().decode(got);
  };
  assert.equal(text({ a: [1, "é", null] }, json, 19), '{"a":[1,"é",null]}');
  assert.equal(text({ a: 1 }, json, 9), undefined); // It had a space somewhere.
  assert.equal(text({ id: 9007199254740992 }, json, 23), undefined); // It may have been ...993.
  assert.equal(text({ a: "1 2", b: "é" }, "application/x-www-form-urlencoded", 14), "a=1+2&b=%C3%A9");
  assert.equal(text({ a: ["1", "2"] }, "application/x-www-form-urlencoded"), undefined);
  assert.equal(text(Buffer.from("raw"), "text/plain"), "raw");
  assert.equal(text(undefined, json), undefined);

  const { worker, handler } = start();
  worker.answer = hello(worker);
  const origin = await serve((request, response) => {
    let read = "";
    request
      .on("data", (part: Buffer) => {
        read += part.toString();
      })
      .on("end", () => {
        handler(Object.assign(request, { body: JSON.parse(read) as unknown }), response);
      });
  });
  const post = (body: string) =>
    fetch(origin, { method: "POST", headers: { "Content-Type": "application/json" }, body });
  assert.equal((await post('{"a":1}')).status, 200);
  assert.deepEqual((await worker.next("request")).body, bytes('{"a":1}'));
  const refused = await post('{ "a": 1 }');
  assert.equal(refused.status, 500);
  assert.match(await refused.text(), /Add Plotgres before it/);
});

test("answers HTTP/2", async () => {
  const { worker, handler } = start();
  worker.answer = hello(worker);
  const server = createHTTP2Server((request, response) => {
    handler(request, response);
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  const session = connect(`http://127.0.0.1:${String((server.address() as { port: number }).port)}`);
  const stream = session.request({ ":path": "/x" });
  const [head] = (await once(stream, "response")) as [Record<string, unknown>];
  assert.equal(head[":status"], 200);
  assert.deepEqual(head["set-cookie"], ["a=1", "b=2"]);
  stream.resume();
  await once(stream, "end");
  assert.ok(
    (await worker.next("request")).headers.some(([name, value]) => name === "Host" && value.startsWith("127.0.0.1")),
  );
  session.close();
  server.close();
});

test("a server that stops by itself is an error, and answers 503", async () => {
  const { worker, handler, log, errors } = start("http://localhost", {}, false);
  const origin = await serve(handler);
  const waiting = fetch(origin);
  worker.say({ type: "log", line: "plotgres: invalid configuration:" });
  worker.say({ type: "log", line: "PLOTGRES_SMTP_PORT must be a port" });
  worker.say({ type: "stopped", code: 1 });
  worker.emit("exit", 1); // More than one thing says so.
  assert.equal((await waiting).status, 503);
  const after = await fetch(origin);
  assert.equal(after.status, 503);
  assert.match(await after.text(), /The log of the application says why/);
  await assert.rejects(handler.ready(), /Plotgres stopped: invalid configuration:\nPLOTGRES_SMTP_PORT must be a port/);
  assert.equal(errors.length, 1);
  assert.equal(log.filter(({ level }) => level === "ERROR").length, 1);
  assert.ok(worker.terminated);
  await handler.close(); // Without effect, and without an error.
});

test("a crash in the middle of an answer cuts it", async () => {
  const { worker, handler, errors } = start();
  const origin = await serve(handler);
  const answer = fetch(origin);
  const { id } = await worker.next("request");
  worker.say({ type: "head", id, status: 200, headers: [] });
  worker.say({ type: "data", id, bytes: bytes("a part") });
  const response = await answer;
  worker.emit("error", new Error("unreachable"));
  await assert.rejects(response.text());
  assert.match(errors[0]?.message ?? "", /unreachable/);
});

test("closes once, and answers 503 from then on", async () => {
  const { worker, handler, errors } = start("http://localhost", {}, false);
  handler.ready().catch(() => undefined);
  const closing = [handler.close(), handler.close()];
  assert.equal((await handler.fetch(new Request("http://localhost/"))).status, 503);
  await Promise.all(closing);
  assert.equal(worker.sent.filter(({ type }) => type === "stop").length, 1);
  assert.ok(worker.terminated);
  assert.deepEqual(errors, []);
  await assert.rejects(handler.ready(), /closed before it was ready/);
});

test("there is one instance for each database and schema", async () => {
  const databaseUrl = "postgres://db/reloaded";
  const first = start("http://localhost", { databaseUrl });
  // What a development server does when it loads a module again.
  const again = start("http://localhost", { databaseUrl });
  assert.equal(again.worker.data, undefined, "there is a second worker");
  again.worker.answer = hello(again.worker);
  first.worker.answer = hello(first.worker);
  assert.equal(await (await again.handler.fetch(new Request("http://localhost/"))).text(), "hello");
  assert.ok(again.log.length > 0, "the new function gets the log");
  const settings = { PLOTGRES_HISTORY_DAYS: 5, PLOTGRES_AUDIT_DAYS: 6 };
  const ordered = start("http://localhost", { databaseUrl: "postgres://db/ordered", settings });
  const reordered = start("http://localhost", {
    databaseUrl: "postgres://db/ordered",
    settings: { PLOTGRES_AUDIT_DAYS: 6, PLOTGRES_HISTORY_DAYS: 5 },
  });
  assert.ok(
    ordered.worker.data !== undefined && reordered.worker.data === undefined,
    "the order of the settings counts",
  );
  // Other settings take its place.
  const changed = start("http://localhost", { databaseUrl, settings: { PLOTGRES_HISTORY_DAYS: 5 } });
  assert.ok(changed.worker.data);
  await first.worker.next("stop");
  assert.equal((await again.handler.fetch(new Request("http://localhost/"))).status, 503);
  // One that ended is started again, and another schema is another installation.
  await changed.handler.close();
  assert.ok(start("http://localhost", { databaseUrl }).worker.data);
  assert.ok(start("http://localhost", { databaseUrl, settings: { PLOTGRES_DATABASE_SCHEMA: "other" } }).worker.data);
});

test("has two addresses at the root of the host", () => {
  const { handler } = start("https://example.com/analytics");
  assert.ok(
    handler.owns("/analytics/api/mcp") &&
      handler.owns("/.well-known/oauth-authorization-server/analytics") &&
      handler.owns("/.well-known/oauth-protected-resource/analytics/api/mcp"),
  );
  assert.ok(!handler.owns("/.well-known/oauth-authorization-server") && !handler.owns("/analytics2"));
  assert.ok(start("https://example.com").handler.owns("/anything"));
});

test("a body that breaks off ends the request", async () => {
  const { worker, handler } = start();
  const body = new ReadableStream<Uint8Array>({
    pull(controller) {
      controller.error(new Error("too large"));
    },
  });
  const answer = handler.fetch(new Request("http://localhost/", { method: "POST", body, duplex: "half" }));
  const { id } = await worker.next("request");
  worker.say({ type: "more", id });
  await assert.rejects(answer, /too large/);
  assert.equal((await worker.next("cancel")).id, id);
});

test("the end of a body waits until the server asks for it", async () => {
  const { worker, handler } = start();
  const origin = await serve(handler);
  const answer = fetch(origin, { method: "POST", body: "hello" });
  const { id } = await worker.next("request");
  await new Promise((resolve) => setTimeout(resolve, 50)); // All of it is here now, so Node tells the end right after the last part.
  worker.say({ type: "more", id });
  assert.equal(new TextDecoder().decode((await worker.next("body")).bytes ?? undefined), "hello");
  // The server is busy with the first part. A worker drops what it did not ask for.
  await new Promise((resolve) => setTimeout(resolve, 50));
  assert.ok(!worker.sent.some(({ type }) => type === "body"), "the end came before anyone asked for it");
  worker.say({ type: "more", id });
  assert.equal((await worker.next("body")).bytes, null);
  worker.say({ type: "head", id, status: 204, headers: [] });
  worker.say({ type: "end", id, error: null });
  assert.equal((await answer).status, 204);
});

test("nobody holds a body that nobody reads any more", async () => {
  for (const end of ["abort", "answer"] as const) {
    const { worker, handler } = start();
    const controller = new AbortController();
    let isFreed = false;
    let parts = 0;
    const body = new ReadableStream<Uint8Array>(
      end === "abort"
        ? {
            cancel() {
              isFreed = true;
            },
          }
        : {
            pull(stream) {
              parts += 1;
              if (parts > 20) {
                isFreed = true; // All of it was read.
                stream.close();
              } else {
                stream.enqueue(bytes("part"));
              }
            },
          },
    );
    const answer = handler.fetch(
      new Request("http://localhost/", { method: "POST", body, duplex: "half", signal: controller.signal }),
    );
    const { id } = await worker.next("request");
    worker.say({ type: "more", id });
    if (end === "abort") {
      controller.abort();
      await assert.rejects(answer);
    } else {
      worker.say({ type: "head", id, status: 413, headers: [] });
      worker.say({ type: "end", id, error: null });
      assert.equal((await answer).status, 413);
    }
    await new Promise((resolve) => setTimeout(resolve, 20));
    assert.ok(isFreed, `after the ${end}`);
  }
});

for (const [what, status, refusal] of [
  [
    "a body that is refused",
    413,
    (id: number): FromWorker[] => [
      { type: "head", id, status: 413, headers: [] },
      { type: "end", id, error: null },
    ],
  ],
  [
    "a server that fails in the middle of a body",
    502,
    (id: number): FromWorker[] => [{ type: "end", id, error: "it failed" }],
  ],
] as const)
  test(`after ${what}, the connection works for the next request`, async () => {
    const { worker, handler } = start();
    worker.answer = ({ id, method }) => {
      if (method === "GET") {
        hello(worker)({ id } as SentRequest);
      } else {
        worker.say({ type: "more", id });
        setTimeout(() => {
          // The first part is there. That is enough to refuse it.
          assert.equal(worker.sent.filter(({ type }) => type === "body").length, 1);
          refusal(id).forEach((message) => {
            worker.say(message);
          });
        }, 100);
      }
    };
    // A connection of its own, because clients that notice the early answer take another one.
    const { port } = new URL(await serve(handler));
    const socket = connectSocket(Number(port), "127.0.0.1");
    servers.push({
      close: () => {
        socket.destroy();
      },
    });
    let received = "";
    socket.setEncoding("utf8").on("data", (text: string) => {
      received += text;
    });
    const statuses = () => received.match(/HTTP\/1\.1 \d+/g) ?? [];
    const until = async (count: number) => {
      for (let waited = 0; statuses().length < count; waited += 10) {
        assert.ok(waited < 3000, `only ${JSON.stringify(statuses())} came`);
        await new Promise((resolve) => setTimeout(resolve, 10));
      }
    };
    socket.write("POST / HTTP/1.1\r\nHost: localhost\r\nContent-Length: 3000000\r\n\r\n");
    socket.write(new Uint8Array(3_000_000));
    await until(1);
    socket.write("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n");
    await until(2);
    assert.deepEqual(statuses(), [`HTTP/1.1 ${String(status)}`, "HTTP/1.1 200"]);
  });

test("keeps the cookies that the application set before", async () => {
  const { worker, handler } = start();
  worker.answer = ({ id }) => {
    worker.say({
      type: "head",
      id,
      status: 200,
      headers: [
        ["Set-Cookie", "a=1"],
        ["Set-Cookie", "b=2"],
        ["X-Of", "Plotgres"],
      ],
    });
    worker.say({ type: "end", id, error: null });
  };
  const origin = await serve((request, response) => {
    response.setHeader("Set-Cookie", "own=0");
    response.setHeader("X-Of", "the application");
    handler(request, response);
  });
  const { headers } = await fetch(origin);
  assert.deepEqual(headers.getSetCookie(), ["own=0", "a=1", "b=2"]);
  assert.equal(headers.get("X-Of"), "Plotgres");
});

test("a client that left before its request arrives here costs nothing", async () => {
  const { worker, handler } = start();
  const handled = new Promise<void>((resolve) => {
    void serve((request, response) => {
      response.on("close", () => {
        setImmediate(() => {
          handler(request, response);
          resolve();
        });
      });
    }).then(async (origin) => {
      const controller = new AbortController();
      const answer = fetch(origin, { signal: controller.signal });
      setTimeout(() => {
        controller.abort();
      }, 50);
      await assert.rejects(answer);
    });
  });
  await handled;
  assert.ok(!worker.sent.some(({ type }) => type === "request"));
});

test("a mistake in a function of the application stays there", async (context) => {
  const failed = context.mock.method(console, "error", () => undefined);
  const { worker, handler } = start(
    "http://localhost",
    {
      log: () => {
        throw new Error("log");
      },
      onError: () => {
        throw new Error("onError");
      },
    },
    false,
  );
  worker.say({ type: "log", line: '{"msg":"x"}' });
  worker.say({ type: "stopped", code: 1 });
  await assert.rejects(handler.ready());
  assert.ok(failed.mock.callCount() >= 3);
});

test("so does one in an asynchronous function", async (context) => {
  const failed = context.mock.method(console, "error", () => undefined);
  const { worker, handler } = start(
    "http://localhost",
    { log: () => Promise.reject(new Error("log")), onError: () => Promise.reject(new Error("onError")) },
    false,
  );
  worker.say({ type: "log", line: '{"msg":"x"}' });
  worker.say({ type: "stopped", code: 1 });
  await assert.rejects(handler.ready());
  await new Promise((resolve) => setImmediate(resolve)); // A rejection that nobody handles would end this process.
  assert.ok(failed.mock.callCount() >= 3);
});

test("does not write a second answer", async () => {
  const { worker, handler } = start();
  const origin = await serve((request, response) => {
    handler(request, response);
    response.writeHead(200).write("from the application");
  });
  const answer = await fetch(origin);
  const { id } = await worker.next("request");
  worker.say({ type: "head", id, status: 200, headers: [["X-Other", "1"]] });
  await assert.rejects(answer.text());
  assert.equal((await worker.next("cancel")).id, id);
});

test("tells the host about work that goes on after an answer", async () => {
  const works: Promise<unknown>[] = [];
  const { worker, handler } = start("http://localhost", {
    waitUntil: (work: Promise<unknown>) => {
      works.push(work);
    },
  });
  worker.answer = hello(worker);
  await (await handler.fetch(new Request("http://localhost/"))).text();
  await works.pop(); // Reading leaves nothing behind, so the server is not asked.
  await (await handler.fetch(new Request("http://localhost/", { method: "POST" }))).text();
  assert.equal(works.length, 1);
  let isOver = false;
  void works[0]?.then(() => {
    isOver = true;
  });
  const { id } = await worker.next("settle");
  await new Promise(setImmediate);
  assert.equal(isOver, false);
  worker.say({ type: "settled", id });
  await works[0];

  // Whoever goes away, or ends the server, leaves nobody waiting.
  worker.answer = undefined;
  const controller = new AbortController();
  const left = handler.fetch(new Request("http://localhost/", { method: "POST", signal: controller.signal }));
  controller.abort();
  await assert.rejects(left);
  worker.say({ type: "settled", id: (await worker.next("settle")).id });
  await works[1];
  const ending = handler.fetch(new Request("http://localhost/", { method: "POST" }));
  await handler.close();
  assert.equal((await ending).status, 503);
  await works[2];
});

test("tells the host about a request that was given up, also one that reads", async () => {
  const works: Promise<unknown>[] = [];
  const { worker, handler } = start("http://localhost", {
    waitUntil: (work: Promise<unknown>) => {
      works.push(work);
    },
  });
  const controller = new AbortController();
  const left = handler.fetch(new Request("http://localhost/api/due-work", { signal: controller.signal }));
  await worker.next("request");
  controller.abort();
  await assert.rejects(left);
  worker.say({ type: "settled", id: (await worker.next("settle")).id });
  await works[0];
});

test("a host that takes no promise, or fails, changes nothing", async (context) => {
  const failed = context.mock.method(console, "error", () => undefined);
  const { worker, handler } = start("http://localhost", {
    waitUntil: () => {
      throw new Error("outside of a request");
    },
  });
  worker.answer = hello(worker);
  assert.equal(await (await handler.fetch(new Request("http://localhost/", { method: "POST" }))).text(), "hello");
  assert.equal(failed.mock.callCount(), 1);
});

test("requests wait for the start, but not health checks", async () => {
  const { worker, handler } = start("http://localhost", {}, false);
  worker.answer = hello(worker);
  assert.equal(await (await handler.fetch(new Request("http://localhost/readyz"))).text(), "hello");
  await worker.next("request");
  const waiting = handler.fetch(new Request("http://localhost/api/due-work"));
  const controller = new AbortController();
  const left = handler.fetch(new Request("http://localhost/left", { signal: controller.signal }));
  controller.abort();
  await assert.rejects(left);
  await new Promise(setImmediate);
  assert.equal(worker.sent.length, 0);
  worker.say({ type: "ready" });
  assert.equal(await (await waiting).text(), "hello");
  assert.deepEqual(
    worker.sent
      .filter(({ type }) => type !== "taken")
      .map((message) => (message.type === "request" ? message.url : message.type)),
    ["/api/due-work", "/left", "cancel"],
  );
});

test("a server that fails at the start answers whoever waits", async () => {
  const { worker, handler } = start("http://localhost", {}, false);
  const waiting = handler.fetch(new Request("http://localhost/"));
  worker.say({ type: "stopped", code: 1 });
  assert.equal((await waiting).status, 503);
});

test("with the level debug, the log says what was passed on, and no secret", async () => {
  const { worker, handler, log } = start("https://example.com/analytics", {
    settings: { PLOTGRES_LOG_LEVEL: "debug" },
  });
  worker.answer = hello(worker);
  const paths = {
    "": "",
    "/": "/",
    "/api/session": "/api/session",
    "/healthz?a=a-secret": "/healthz",
    "/questions/a-secret?city=a-secret": "/questions/...",
    "/api/incoming-events/a-secret?b=a-secret": "/api/incoming-events/...",
    "/api/public/cards/a-secret/run": "/api/public/...",
    // Go reads these as the same address, or as one that nobody knows.
    "/%61pi/incoming-events/a-secret": "/...",
    "/api/incoming%2Devents/a-secret": "/api/...",
    "/api//a-secret": "/api/...",
    "//api/a-secret": "/...",
    "/A-SECRET-a-secret": "/...",
    [`/${"a-secret".repeat(5)}`]: "/...",
  };
  for (const path of Object.keys(paths)) {
    await handler.fetch(
      new Request(`https://example.com/analytics${path}`, {
        headers: { Cookie: "a-secret", Authorization: "a-secret" },
      }),
      { clientAddress: "127.0.0.1" },
    );
  }
  const lines = log.filter(({ level }) => level === "DEBUG");
  assert.deepEqual(
    [lines[0]?.msg, lines[0]?.path, lines[0]?.origin],
    ["Plotgres answers below this path", "/analytics", "https://example.com"],
  );
  assert.deepEqual(
    lines.slice(1).map(({ msg, path }) => [msg, path]),
    Object.values(paths).map((path) => ["the application passed a request on", `/analytics${path}`]),
  );
  assert.doesNotMatch(JSON.stringify(log), /a-secret/);

  const quiet = start();
  quiet.worker.answer = hello(quiet.worker);
  await quiet.handler.fetch(new Request("http://localhost/api/incoming-events/a-secret"), {
    clientAddress: "127.0.0.1",
  });
  assert.ok(quiet.log.every(({ level }) => level !== "DEBUG"));
});
