import { beforeEach, expect, test, vi } from "vitest";

import { Database, isMissing, isStopped } from "./database";
import type { FromDatabase, PostgresFiles, ToDatabase } from "./messages";

/** A worker that answers when the test says so. */
const FakeWorker = vi.hoisted(
  () =>
    class FakeWorker {
      static readonly workers: FakeWorker[] = [];
      onmessage: ((event: { data: FromDatabase }) => void) | undefined;
      readonly received: ToDatabase["type"][] = [];
      readonly terminate = vi.fn();

      constructor() {
        FakeWorker.workers.push(this);
      }

      postMessage(message: ToDatabase) {
        this.received.push(message.type);
      }

      answer(data: FromDatabase) {
        this.onmessage?.({ data });
      }
    },
);
const { workers } = FakeWorker;
vi.mock("./database.worker?worker", () => ({ default: FakeWorker }));
beforeEach(() => {
  workers.length = 0;
});

const worker = (index: number) => {
  const found = workers[index];
  if (found === undefined) {
    throw new Error(`Worker ${String(index)} was not started.`);
  }
  return found;
};
/** The database can be used. */
const open = (index: number, isAlone = false) => {
  worker(index).answer({ type: "open", version: "19.0" });
  return settle().then(() => {
    worker(index).answer({ type: "complete", isAlone });
  });
};
const start = () => new Database({} as PostgresFiles, {});
const outcomeOf = (work: Promise<void>) =>
  work.then(
    () => "done",
    (error: unknown) => (isStopped(error) ? "stopped" : error),
  );
const settle = () => new Promise((resolve) => setTimeout(resolve));

test("stopping what runs starts a new database", async () => {
  const database = start();
  await open(0);
  const first = outcomeOf(database.execute(new Uint8Array(1), vi.fn()));
  await settle();
  expect(worker(0).received).toEqual(["open", "execute"]);
  database.restart();
  expect(await first).toBe("stopped");
  expect(worker(0).terminate).toHaveBeenCalled();
  expect(workers).toHaveLength(2);
});

test("stopping what waits for a database that is being made does not begin again", async () => {
  const database = start();
  const waits = outcomeOf(database.execute(new Uint8Array(1), vi.fn()));
  database.restart();
  database.restart();
  expect(await waits).toBe("stopped");
  expect(workers).toHaveLength(1);
  expect(worker(0).terminate).not.toHaveBeenCalled();

  await open(0);
  const next = outcomeOf(database.execute(new Uint8Array(1), vi.fn()));
  await settle();
  worker(0).answer({ type: "done" });
  expect(await next).toBe("done");
  // What was stopped is not sent later.
  expect(worker(0).received).toEqual(["open", "execute"]);
});

test("a database that could not be opened can be started again", async () => {
  const database = start();
  worker(0).answer({ type: "failed", reason: "no memory" });
  await expect(database.ready).rejects.toThrow("no memory");
  database.restart();
  await open(1);
  await database.ready;
  expect(await database.version).toBe("19.0");
});

test("cancelling while the second database is made does not make both again", async () => {
  const database = start();
  worker(0).answer({ type: "open", version: "19.0" });
  expect(await database.version).toBe("19.0");
  const waits = outcomeOf(database.execute(new Uint8Array(1), vi.fn()));
  database.restart();
  expect(await waits).toBe("stopped");
  expect(workers).toHaveLength(1);
});

test("it tells when it cannot start again", async () => {
  const database = start();
  database.onNotRestarted = vi.fn();
  await open(0);
  await database.ready;
  database.restart();
  worker(1).answer({ type: "open", version: "19.0" });
  await settle();
  worker(1).answer({ type: "failed", reason: "the second database is missing" });
  await expect(database.ready).rejects.toThrow("missing");
  expect(database.onNotRestarted).toHaveBeenCalledOnce();
});

test("without the second database, the first one goes on and is not made again", async () => {
  const database = start();
  await open(0, true);
  const error: unknown = await database.execute(new Uint8Array(1), vi.fn(), true).catch((reason: unknown) => reason);
  expect(isMissing(error)).toBe(true);
  const shop = outcomeOf(database.execute(new Uint8Array(1), vi.fn()));
  await settle();
  worker(0).answer({ type: "done" });
  expect(await shop).toBe("done");
  expect(workers).toHaveLength(1);
});
