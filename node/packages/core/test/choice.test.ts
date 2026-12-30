/* Which of the two runs, with made-up programs. scripts/test-node.sh has the real one. */
import assert from "node:assert/strict";
import { EventEmitter, once } from "node:events";
import { chmodSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, test } from "node:test";

import { Choice, findProgram, type RunAs } from "../lib/choice.js";
import type { FromWorker, ToWorker, WorkerData } from "../lib/messages.js";

const folder = mkdtempSync(join(tmpdir(), "plotgres-choice-"));
const choices: Choice[] = [];
after(async () => {
  await Promise.all(choices.map((choice) => choice.terminate())); // Those of a test that failed go on otherwise.
  rmSync(folder, { recursive: true });
});
const data: WorkerData = { settings: [["PLOTGRES_ENCRYPTION_KEY", "a secret"]], certificates: "", runtime: {} };

let count = 0;
/** A program for the shell. It has no PATH. */
function program(script: string, mode = 0o755): string {
  const file = join(folder, `program-${String(++count)}`);
  writeFileSync(file, `#!/bin/sh\n${script}\n`);
  chmodSync(file, mode);
  return file;
}
const hello = "printf 'p\\0\\0\\0\\0\\0\\0\\0\\0\\0\\0'";

class FakeWorker extends EventEmitter {
  readonly sent: ToWorker[] = [];
  postMessage(message: ToWorker) {
    this.sent.push(message);
  }
  terminate() {
    return Promise.resolve(0);
  }
}

function choose(found: string | { reason: string }, runAs: RunAs = "auto") {
  const workers: FakeWorker[] = [];
  const messages: FromWorker[] = [];
  const choice = new Choice(
    data,
    runAs,
    () => {
      const worker = new FakeWorker();
      workers.push(worker);
      return worker;
    },
    () => (typeof found === "string" ? { file: found } : found),
  );
  choices.push(choice);
  choice.on("message", (message) => {
    messages.push(message);
  });
  const next = async (type: FromWorker["type"]) => {
    for (;;) {
      const message = messages.find((one) => one.type === type);
      if (message !== undefined) {
        return message;
      }
      await once(choice, "message");
    }
  };
  return { choice, workers, messages, next };
}

const onUnix = { skip: process.platform === "win32" };

for (const [what, found, reason] of [
  ["is not installed", () => ({ reason: "it is not installed" }), /^it is not installed$/],
  ["is not there", () => join(folder, "missing"), /cannot be started: .*ENOENT/],
  ["may not be executed", () => program(hello, 0o644), /cannot be started: .*EACCES/],
  [
    "ends before it says hello",
    () => program("echo wrong processor >&2; exit 3"),
    /cannot be started: it ended with code 3: wrong processor/,
  ],
  ["is ended by the system", () => program("kill -9 $$"), /it was ended by SIGKILL/],
  ["is another program", () => program("echo usage of something else; read line"), /it is another program/],
] as const)
  test(`WebAssembly runs if the program ${what}`, onUnix, async () => {
    const { choice, workers, next } = choose(found());
    const request: ToWorker = { type: "request", id: 1, method: "GET", url: "/", headers: [], body: false };
    choice.postMessage(request, []);
    const message = await next("runs");
    assert.ok(message.type === "runs" && message.as === "webassembly");
    assert.match(message.reason, reason);
    assert.equal(workers.length, 1);
    assert.deepEqual(workers[0]?.sent, [request], "a request from before is lost");

    const forced = choose(found(), "program");
    const [error] = (await once(forced.choice, "error")) as [Error];
    assert.match(error.message, /^it should run as a program, but /);
    assert.equal(forced.workers.length, 0);
  });

test("a program that has started and fails is an error, and nothing takes its place", onUnix, async () => {
  const { workers, messages, next } = choose(
    program(`${hello}; /bin/sleep 0.1; echo 'plotgres: the database is gone' >&2; exit 1`),
  );
  assert.deepEqual(await next("stopped"), { type: "stopped", code: 1 });
  assert.deepEqual(
    messages.filter(({ type }) => type === "log"),
    [{ type: "log", line: "plotgres: the database is gone" }],
  );
  assert.equal(workers.length, 0);
});

test(
  "a program gets the settings only after it said hello, and never in its arguments or environment",
  onUnix,
  async () => {
    const seen = join(folder, "seen");
    const { choice, next } = choose(program(`{ echo "$@"; /usr/bin/env; } >${seen}; ${hello}; /bin/cat >>${seen}`));
    process.env.PGPASSWORD = "secret of the application";
    await next("runs");
    delete process.env.PGPASSWORD;
    for (let i = 0; i < 100 && !readFileSync(seen, "utf8").includes("a secret"); i++) {
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
    const [before = "", sent = ""] = readFileSync(seen, "utf8").split("s\0\0\0\0\0\0");
    assert.match(before, /^in-node\n/);
    assert.doesNotMatch(before, /secret|PATH=\/(?!usr|bin|sbin)|HOME=/);
    assert.match(sent, /"PLOTGRES_ENCRYPTION_KEY","a secret"/);
    await choice.terminate();
  },
);

test("the settings can choose WebAssembly, and then no program starts", async () => {
  const { next, workers } = choose({ reason: "nobody should ask" }, "webassembly");
  assert.deepEqual(await next("runs"), {
    type: "runs",
    as: "webassembly",
    reason: "the settings say so",
    isWanted: true,
  });
  assert.equal(workers.length, 1);
});

test("an end before it is clear what runs starts nothing else", onUnix, async () => {
  const { choice, next, workers } = choose(program("/bin/sleep 0.2; exit 3"));
  choice.postMessage({ type: "stop" }, []);
  assert.deepEqual(await next("stopped"), { type: "stopped", code: 0 });
  assert.equal(workers.length, 0);

  const another = choose(program("exec /bin/sleep 60"));
  await another.choice.terminate();
  assert.equal(another.workers.length, 0);
});

test("a system without a program says so", () => {
  assert.deepEqual(findProgram("aix-ppc64"), { reason: "there is no program for aix-ppc64" });
  assert.match((findProgram("linux-x64") as { reason: string }).reason, /@plotgres\/linux-x64 is not installed/);
});

test("if nothing can run, it is an error that the application can handle", onUnix, async () => {
  const choice = new Choice(
    data,
    "auto",
    () => {
      throw new Error("no threads");
    },
    () => ({ file: join(folder, "missing") }),
  );
  const [error] = (await once(choice, "error")) as [Error];
  assert.equal(error.message, "no threads");
});

/** Reads the frames that a program gets, and answers with those of `reply`. */
const asker = (reply: string) => program(`${hello}; ${reply} exec /bin/cat >>"${join(folder, "sent")}"`);

test("a large body goes to the program in parts, each when it is asked for", onUnix, async () => {
  const more = "printf 'm\\0\\0\\0\\0\\0\\7\\0\\0\\0\\0';";
  // It asks three times, and gets two parts and the end.
  const { choice, next } = choose(asker(`/bin/sleep 0.3; ${more} ${more} ${more}`));
  writeFileSync(join(folder, "sent"), "");
  await next("runs");
  const size = 300_000;
  choice.postMessage(
    { type: "request", id: 7, method: "POST", url: "/", headers: [], body: new Uint8Array(size).fill(120) },
    [],
  );
  const frames = () => {
    const all = readFileSync(join(folder, "sent"));
    const found: [kind: string, length: number][] = [];
    for (let at = 0; at + 11 <= all.length;) {
      const length = all.readUInt32BE(at + 7);
      found.push([String.fromCharCode(all[at] ?? 0), length]);
      at += 11 + length;
    }
    return found.filter(([kind]) => kind === "b" || kind === "e");
  };
  for (let i = 0; i < 200 && !frames().some(([kind]) => kind === "e"); i++) {
    await new Promise((resolve) => setTimeout(resolve, 20));
  }
  assert.deepEqual(frames(), [
    ["b", 256 << 10],
    ["b", size - (256 << 10)],
    ["e", 0],
  ]);
  await choice.terminate();
});

test("headers that are too large are refused before they get to the program", onUnix, async () => {
  const { choice, messages, next } = choose(asker(""));
  await next("runs");
  choice.postMessage(
    { type: "request", id: 1, method: "GET", url: "/", headers: [["X-Large", "x".repeat(2 << 20)]], body: false },
    [],
  );
  await next("end");
  assert.deepEqual(
    messages.filter(({ type }) => type === "head"),
    [{ type: "head", id: 1, status: 431, headers: [] }],
  );
  await choice.terminate();
});

test("a program that is ended by force keeps no body", onUnix, async () => {
  assert.ok(gc !== undefined, "run this with --expose-gc");
  writeFileSync(join(folder, "sent"), "");
  const { choice, next } = choose(asker(""));
  await next("runs");
  const pass = () => {
    const body = new Uint8Array(1000);
    choice.postMessage({ type: "request", id: 1, method: "POST", url: "/", headers: [], body }, []);
    return new WeakRef(body);
  };
  const body = pass(); // The program never asks for it.
  await choice.terminate();
  await new Promise((resolve) => setTimeout(resolve, 20));
  gc();
  assert.equal(body.deref(), undefined);
});

test("a start that fails keeps nothing of the requests that waited", onUnix, async () => {
  assert.ok(gc !== undefined, "run this with --expose-gc");
  const { choice } = choose(program("/bin/sleep 0.2; exit 3"), "program");
  const wait = (body: Uint8Array<ArrayBuffer>) => {
    choice.postMessage({ type: "request", id: 1, method: "POST", url: "/", headers: [], body }, []);
    return new WeakRef(body);
  };
  const before = wait(new Uint8Array(1000));
  await once(choice, "error");
  const after = wait(new Uint8Array(1000));
  await new Promise((resolve) => setTimeout(resolve, 20));
  gc();
  assert.deepEqual([before.deref(), after.deref()], [undefined, undefined]);
});
