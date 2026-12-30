import assert from "node:assert/strict";
import { once } from "node:events";
import { createServer, type Server, type Socket } from "node:net";
import { afterEach, test } from "node:test";

import { createSockets, type SocketEvents } from "../lib/sockets.js";

let server: Server | undefined;
afterEach(() => {
  server?.close();
});

async function listen(accept: (socket: Socket) => void): Promise<number> {
  server = createServer({ allowHalfOpen: true }, accept).listen(0, "127.0.0.1");
  await once(server, "listening");
  return (server.address() as { port: number }).port;
}

/** What Go does: it keeps what happened, and can wait for something. */
function record(sockets: ReturnType<typeof createSockets>) {
  const events: [name: string, ...rest: unknown[]][] = [];
  let changed = () => undefined as unknown;
  for (const name of ["opened", "received", "drained", "ended", "failed", "found"] satisfies (keyof SocketEvents)[]) {
    (sockets as unknown as Record<string, unknown>)[name] = (_id: number, ...rest: unknown[]) => {
      events.push([
        name,
        ...rest.map((value) => (value instanceof Uint8Array ? Buffer.from(value).toString() : value)),
      ]);
      changed();
    };
  }
  const wait = async (name: string) => {
    for (;;) {
      const found = events.find(([event]) => event === name);
      if (found) {
        return found.slice(1);
      }
      await new Promise((resolve) => {
        changed = () => {
          resolve(undefined);
        };
      });
    }
  };
  return { events, wait };
}

test("sends, receives, and tells the end of both sides apart", async () => {
  const port = await listen((socket) => {
    socket
      .on("data", (data) => {
        socket.write(`got ${data.toString()}`);
      })
      .on("end", () => {
        socket.end(" bye");
      });
  });
  const sockets = createSockets();
  const { events, wait } = record(sockets);
  sockets.open(1, "127.0.0.1", port);
  await wait("opened");
  assert.equal(sockets.write(1, Buffer.from("hello")), true);
  await wait("received");
  sockets.end(1); // The server can still answer.
  await wait("ended");
  assert.equal(
    events
      .filter(([name]) => name === "received")
      .map(([, text]) => text)
      .join(""),
    "got hello bye",
  );
  while (sockets.count() > 0) {
    // The test fails after its time limit.
    await new Promise(setImmediate);
  }
  assert.ok(!events.some(([name]) => name === "failed"));
});

test("stops when the other side does not read, and goes on when it does", async () => {
  let accepted: Socket | undefined;
  const port = await listen((socket) => {
    accepted = socket.pause();
  });
  const sockets = createSockets();
  const { wait } = record(sockets);
  sockets.open(1, "127.0.0.1", port);
  await wait("opened");
  let written = 0;
  while (sockets.write(1, Buffer.alloc(65_536)) || written < 5) {
    written++;
    assert.ok(written < 1000, "nothing said stop");
    await new Promise(setImmediate);
  }
  accepted?.resume();
  await wait("drained");
  sockets.close(1);
});

test("sends what was written before it was closed", async () => {
  const received = new Promise<string>((resolve) => {
    void listen((socket) => {
      let text = "";
      socket
        .on("data", (data) => {
          text += data.toString();
        })
        .on("end", () => {
          resolve(text);
          socket.end();
        });
    }).then(async (port) => {
      const sockets = createSockets();
      const { wait } = record(sockets);
      sockets.open(1, "127.0.0.1", port);
      await wait("opened");
      sockets.write(1, Buffer.from("x".repeat(3_000_000)));
      sockets.close(1);
    });
  });
  assert.equal((await received).length, 3_000_000);
});

test("says why a connection fails", async () => {
  const sockets = createSockets();
  const { wait } = record(sockets);
  sockets.open(1, "127.0.0.1", 1);
  assert.equal((await wait("failed"))[0], "ECONNREFUSED");
  assert.equal(sockets.count(), 0);
});

test("looks up names, but never while it connects", async () => {
  const sockets = createSockets();
  const { events, wait } = record(sockets);
  assert.throws(() => {
    sockets.open(1, "localhost", 80);
  }, /Only an address/);
  sockets.lookup(2, "localhost");
  const [code, addresses] = await wait("found");
  assert.equal(code, null);
  assert.ok((addresses as string[]).some((address) => address === "127.0.0.1" || address === "::1"));
  events.length = 0;
  sockets.lookup(3, "missing.invalid");
  assert.ok(["ENOTFOUND", "EAI_AGAIN"].includes((await wait("found"))[0] as string));
});
