/* The program that the package starts: when it runs, how it ends, and what others can see of it. */
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { once } from "node:events";
import { chmodSync, existsSync, readdirSync, readFileSync, readlinkSync, renameSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { after, before, describe, test } from "node:test";

import {
  type Application,
  connect,
  encryptionKey,
  howItRuns,
  isAlive,
  isRunning,
  logOf,
  makeReader,
  newDatabase,
  Person,
  programEnds,
  run,
  setUp,
  startApplication,
  until,
} from "./support.ts";

const path = process.env.TEST_PATH ?? "";
const onUnix = { skip: process.platform === "win32" };
const started: Application[] = [];
async function stopAll() {
  const all = started.splice(0);
  // First all of them: one that fails must not leave the others, which would keep this process alive.
  await Promise.all(all.map((application) => application.stop()));
  for (const application of all) {
    const { pid } = logOf(application).find(({ runs_as: runsAs }) => runsAs === "program") ?? {};
    if (typeof pid === "number") {
      await programEnds(pid);
    }
  }
}
after(stopAll);

async function start(
  more: Record<string, string> = {},
  options: Parameters<typeof startApplication>[2] = {},
): Promise<Application> {
  const application = await startApplication(
    ["apps/program.js"],
    { PLOTGRES_DATABASE_URL: (await newDatabase()).url, ...more },
    { path, ...options },
  );
  started.push(application);
  return application;
}
const isUp = async (application: Application) => (await fetch(`${application.origin + path}/readyz`)).status;
async function childOf(application: Application): Promise<number> {
  const { runs_as: runsAs, pid } = await howItRuns(application);
  assert.equal(runsAs, "program");
  assert.ok(pid !== undefined && isAlive(pid));
  return pid;
}
/** Messages of the application from now on. */
const errorOf = (application: Application) =>
  new Promise<string>((resolve) => {
    application.process.on("message", (message: { error?: string }) => {
      if (message.error !== undefined) {
        resolve(message.error);
      }
    });
  });

describe("the end of the application is the end of the program", () => {
  for (const [how, end] of [
    ["SIGKILL", (application) => application.process.kill("SIGKILL")],
    ["process.exit", (application) => application.process.send({ end: "exit" })],
    ["an error that nobody catches", (application) => application.process.send({ end: "crash" })],
    ["process.abort", (application) => application.process.send({ end: "abort" })],
  ] as [string, (application: Application) => unknown][]) {
    test(how, async () => {
      await makeReader();
      const [application, other] = await Promise.all([start(), start()]);
      const [child, another] = [await childOf(application), await childOf(other)];
      assert.notEqual(child, another);
      const ada = await setUp(application, path);
      const mark = `orphan_${String(child)}`;
      run(ada, await connect(ada, "Shop"), `SELECT pg_sleep(60) AS ${mark}`).catch(() => undefined);
      await until("the query to run", () => isRunning(mark));

      const ended = once(application.process, "exit");
      end(application);
      await ended;
      const begin = performance.now();
      await programEnds(child);
      assert.ok(performance.now() - begin < 7000, `it took ${String(performance.now() - begin)} ms`);
      // Windows ends the program together with the application, so it cannot cancel anything. PostgreSQL finishes the query.
      if (process.platform !== "win32") {
        await until("the query to end", async () => !(await isRunning(mark)));
      }
      assert.equal(await isUp(other), 200);
      assert.ok(isAlive(another));
    });
  }

  test("a signal for all of them is for the application, which decides", onUnix, async () => {
    const application = await start({ HANDLES_SIGNALS: "true" });
    const child = await childOf(application);
    for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"] as const) {
      process.kill(child, signal);
    }
    await new Promise((resolve) => setTimeout(resolve, 300));
    assert.ok(isAlive(child));
    assert.equal(await isUp(application), 200);
    process.kill(child, "SIGINT");
    application.process.kill("SIGINT");
    assert.equal((await once(application.process, "exit"))[0], 0);
    assert.match(application.output(), /shutting down/);
    assert.doesNotMatch(application.output(), /Plotgres stopped/);
    await programEnds(child);
  });
});

test("a crash of the program answers 503, and the application goes on", async () => {
  const application = await start();
  const error = errorOf(application);
  process.kill(await childOf(application), "SIGKILL");
  assert.match(await error, /^Plotgres stopped: it (was ended by SIGKILL|ended with code \d+)$/);
  assert.equal(await isUp(application), 503);
  assert.equal(
    logOf(application).filter(({ runs_as: runsAs }) => runsAs !== undefined).length,
    1,
    "something else started",
  );
});

describe("a program that has started is never replaced", () => {
  for (const [what, setting, reason] of [
    ["a wrong setting", { PLOTGRES_SMTP_PORT: "none" }, /PLOTGRES_SMTP_HOST/],
    [
      "a database that is not there",
      { PLOTGRES_DATABASE_URL: "postgres://nobody:secret-of-the-database@127.0.0.1:1/none" },
      /connect/,
    ],
  ] as [string, Record<string, string>, RegExp][]) {
    test(what, async () => {
      const application = await start(setting, {
        isAnswer: async (origin) => (await fetch(`${origin + path}/healthz`)).status === 503,
      });
      const end = await until("the error", () => logOf(application).find(({ level }) => level === "ERROR"));
      assert.match(String(end.msg), reason);
      assert.doesNotMatch(application.output(), /secret-of-the-database/);
      assert.deepEqual(
        logOf(application).flatMap(({ runs_as: runsAs }) => runsAs ?? []),
        ["program"],
      );
    });
  }
});

test("others see no secret, and no way in", onUnix, async () => {
  const { url } = await newDatabase();
  // Without sslmode, that in PGSSLMODE would count if anything read it, and the certificate would be refused.
  const address = new URL(url);
  address.searchParams.delete("sslmode");
  const application = await start({ PLOTGRES_DATABASE_URL: address.href });
  const child = await childOf(application);
  const visible =
    process.platform === "linux"
      ? readFileSync(`/proc/${String(child)}/cmdline`, "latin1") +
        readFileSync(`/proc/${String(child)}/environ`, "latin1")
      : execFileSync("ps", ["eww", "-o", "command=", "-p", String(child)]).toString();
  assert.match(visible, /in-node/);
  for (const secret of [
    encryptionKey,
    address.password,
    "secret-of-the-application",
    "PGHOST",
    "DATABASE_URL",
    "PLOTGRES_",
  ]) {
    assert.ok(!visible.includes(secret), `${secret} can be seen`);
  }
  if (process.platform === "linux") {
    // Every socket of it that listens, whatever its kind.
    const sockets = new Set(
      readdirSync(`/proc/${String(child)}/fd`).flatMap((file) => {
        try {
          return /^socket:\[(\d+)\]$/.exec(readlinkSync(`/proc/${String(child)}/fd/${file}`))?.[1] ?? [];
        } catch {
          return []; // It was closed in the meantime.
        }
      }),
    );
    assert.ok(sockets.size > 0);
    const listening = ["tcp", "tcp6"]
      .flatMap((kind) =>
        readFileSync(`/proc/${String(child)}/net/${kind}`, "utf8")
          .split("\n")
          .slice(1),
      )
      .map((line) => line.trim().split(/\s+/))
      .filter((fields) => fields[3] === "0A")
      .map((fields) => fields[9] ?? "");
    const named = readFileSync(`/proc/${String(child)}/net/unix`, "utf8")
      .split("\n")
      .slice(1)
      .map((line) => line.trim().split(/\s+/))
      .filter((fields) => fields.length > 7)
      .map((fields) => fields[6] ?? "");
    assert.deepEqual(
      [...listening, ...named].filter((inode) => sockets.has(inode)),
      [],
    );
  } else {
    const files = execFileSync("lsof", ["-nP", "-a", "-p", String(child), "-i"]).toString();
    assert.match(files, /ESTABLISHED/); // To PostgreSQL.
    assert.doesNotMatch(files, /LISTEN/);
  }
});

describe("where the program cannot run", () => {
  const name = `@plotgres/${process.platform}-${process.arch}`;
  const require = createRequire(join(import.meta.dirname, "apps", "package.json"));
  const folder = dirname(
    require.resolve(`${name}/package.json`, { paths: [dirname(require.resolve("@plotgres/core/package.json"))] }),
  );
  const file = join(folder, process.platform === "win32" ? "plotgres.exe" : "plotgres");

  before(stopAll); // Windows does not move the file of a program that runs.

  async function check(reason: RegExp) {
    const application = await start();
    const how = await howItRuns(application);
    assert.deepEqual([how.runs_as, how.level], ["webassembly", "WARN"]);
    assert.match(how.reason ?? "", reason);
    const ada: Person = await setUp(application, path);
    assert.equal((await ada.get("GET", "/api/account")).email, "ada@example.com");
    // Who asks for the program gets an error, and nothing else.
    const forced = await start(
      { PLOTGRES_RUN_AS: "program" },
      { isAnswer: async (origin) => (await fetch(`${origin + path}/healthz`)).status === 503 },
    );
    assert.match(
      String((await until("the error", () => logOf(forced).find(({ level }) => level === "ERROR"))).msg),
      /it should run as a program, but /,
    );
    assert.ok(logOf(forced).every(({ runs_as: runsAs }) => runsAs === undefined));
  }

  test("its package is missing", async () => {
    renameSync(folder, `${folder}-away`);
    try {
      await check(/is not installed/);
    } finally {
      renameSync(`${folder}-away`, folder);
    }
  });

  test("it may not be executed", onUnix, async () => {
    chmodSync(file, 0o644);
    try {
      await check(/EACCES/);
    } finally {
      chmodSync(file, 0o755);
    }
  });

  test("the settings want WebAssembly", async () => {
    assert.ok(existsSync(file));
    const how = await howItRuns(await start({ PLOTGRES_RUN_AS: "webassembly" }));
    assert.deepEqual([how.runs_as, how.level], ["webassembly", "INFO"]);
  });
});

test("a request that waits for a start that fails gets 503", async () => {
  // The first requests come before the program has read its settings.
  const application = await start(
    { PLOTGRES_SMTP_PORT: "none" },
    {
      isAnswer: async (origin) => {
        const { status } = await fetch(`${origin + path}/api/account`);
        assert.equal(status, 503);
        return true;
      },
    },
  );
  await until("the error", () => logOf(application).find(({ level }) => level === "ERROR"));
});
