/* What is due, on a host that starts a process with a request, stops it between two, and ends it without a word. */
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { readFileSync } from "node:fs";
import { connect as connectTo, createServer, type Socket } from "node:net";
import { after, before, describe, test } from "node:test";

import { startMailServer } from "./mail.ts";
import {
  type Application,
  connect,
  howItRuns,
  isAlive,
  isRunning,
  logOf,
  makeReader,
  newDatabase,
  password,
  Person,
  postgres,
  setUp,
  sql,
  startApplication,
  until,
} from "./support.ts";

const path = process.env.TEST_PATH ?? "";
const cronSecret = "made-up-secret-of-cron";
const email = "ada@example.com";

/** Whether the process stands still. */
const isStopped = ({ process: { pid } }: Application) =>
  (process.platform === "linux"
    ? /\) (\w)/.exec(readFileSync(`/proc/${String(pid)}/stat`, "utf8"))?.[1]
    : execFileSync("ps", ["-o", "stat=", "-p", String(pid)])
        .toString()
        .trim()
  )?.startsWith("T") ?? false;

describe("a host that stops the process between requests", () => {
  let mail: Awaited<ReturnType<typeof startMailServer>>;
  let database: Awaited<ReturnType<typeof newDatabase>>;
  let environment: Record<string, string>;
  let frozen: Application;
  let ada: Person;
  let connection: string;
  const started: Application[] = [];

  const start = async (more: Record<string, string> = {}) => {
    const application = await startApplication(["apps/serverless.js"], { ...environment, ...more }, { path });
    started.push(application);
    return application;
  };
  /** Such a host wakes the process up before it passes a request on. */
  const wake = async (application: Application) => {
    await until("the process to stand still", () => isStopped(application));
    application.process.kill("SIGCONT");
  };
  const callRoute = async ({ origin }: Application) => {
    const response = await fetch(`${origin + path}/api/due-work`, {
      headers: { Authorization: `Bearer ${cronSecret}` },
    });
    assert.equal(response.status, 200, await response.clone().text());
    return (await response.json()) as {
      succeeded: number;
      interrupted: number;
      messages_sent: number;
      still_due: number;
    };
  };
  const makeDue = () =>
    sql(
      "UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'",
      database.name,
    );

  before(async () => {
    await makeReader();
    mail = await startMailServer();
    database = await newDatabase();
    environment = {
      PLOTGRES_DATABASE_URL: `${database.url}&pool_max_conn_idle_time=5s`,
      PLOTGRES_DATABASE_CONNECTIONS: "3",
      PLOTGRES_DUE_WORK: "route",
      PLOTGRES_CRON_SECRET: cronSecret,
      PLOTGRES_CRON_SECONDS: "20",
      PLOTGRES_SMTP_HOST: "localhost",
      PLOTGRES_SMTP_PORT: String(mail.port),
      PLOTGRES_SMTP_TLS: "tls",
      PLOTGRES_SMTP_FROM: "plotgres@example.com",
      NODE_EXTRA_CA_CERTS: mail.authority,
    };
  });
  after(() => {
    for (const application of started) {
      application.process.kill("SIGKILL"); // It works on a process that stands still too.
      for (const { pid } of logOf(application)) {
        if (typeof pid === "number" && isAlive(pid)) {
          process.kill(pid, "SIGCONT"); // So that the program notices, which stands still too.
        }
      }
    }
    mail.server.close();
  });

  test("several processes that start at the same moment make the tables once", async () => {
    const all = await Promise.all([start(), start(), start(), start()]);
    // Each start makes a new token while there is no user, and only the newest one works.
    await sql("UPDATE plotgres.instance_settings SET setup_token_hash = NULL", database.name);
    for (const one of all) {
      await one.stop();
    }
    const first = await start();
    ada = await setUp(first, path);
    connection = await connect(ada, "Shop");
    await first.stop();
    frozen = await start({ FREEZE: "true" });
    ada = new Person(frozen.origin + path);
  });

  test("the process stands still after an answer, and an email arrives all the same", async () => {
    await wake(frozen);
    await ada.get("POST", "/api/session", { email, password });
    await until("the process to stand still", () => isStopped(frozen));
    await wake(frozen);
    const answer = await ada.ask("POST", "/api/password-reset", { email });
    assert.equal(answer.status, 204);
    await until("the process to stand still", () => isStopped(frozen));
    assert.equal(mail.mails.length, 1, "the email did not leave before the process stood still");
    // Somebody without an account gets the same answer.
    await wake(frozen);
    assert.equal((await ada.ask("POST", "/api/password-reset", { email: "nobody@example.com" })).status, 204);
    await until("the process to stand still", () => isStopped(frozen));
    assert.equal(mail.mails.length, 1);
  });

  test("goes on after its connections to PostgreSQL ended while it stood still", async () => {
    await sql(`SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = '${database.name}'`);
    await wake(frozen);
    assert.equal((await ada.get("GET", "/api/account")).email, email);
    await until("the process to stand still", () => isStopped(frozen));
  });

  test("a call does what is due, also in a process that just started", async () => {
    await wake(frozen);
    const { id } = await ada.get<{ id: string }>("POST", "/api/questions", {
      connection_id: connection,
      name: "Stock",
      description: "",
      kind: "sql",
      sql: "SELECT 1 AS n",
      parameters: [],
      visualization: { type: "table" },
    });
    await until("the process to stand still", () => isStopped(frozen));
    await wake(frozen);
    await ada.get("POST", `/api/questions/${id}/alerts`, {
      name: "Stock",
      condition: { kind: "rows" },
      schedule: { frequency: "interval", interval_minutes: 5 },
      repeat: { kind: "once" },
      include: { question: false, condition: false, value: false },
      destinations: [{ channel: "email", recipient: email }],
    });
    await until("the process to stand still", () => isStopped(frozen));
    await makeDue();
    const before = mail.mails.length;
    const done = await callRoute(await start());
    assert.deepEqual([done.succeeded, done.messages_sent, done.still_due], [1, 1, 0]);
    assert.equal(mail.mails.length, before + 1);
  });

  test("a process that is ended in the middle leaves nothing that runs for ever, and nothing twice", async () => {
    const mark = `ended_${randomUUID().slice(0, 8)}`;
    await wake(frozen);
    const { id } = await ada.get<{ id: string }>("POST", "/api/questions", {
      connection_id: connection,
      name: "Slow",
      description: "",
      kind: "sql",
      sql: `SELECT pg_sleep(3)::text AS ${mark}`,
      parameters: [],
      visualization: { type: "table" },
    });
    await until("the process to stand still", () => isStopped(frozen));
    await wake(frozen);
    await ada.get("PUT", `/api/questions/${id}/schedule`, { frequency: "daily", time: "07:00", time_zone: "UTC" });
    await until("the process to stand still", () => isStopped(frozen));
    await sql(
      "UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second' WHERE kind = 'question_result'",
      database.name,
    );
    const ending = await start();
    const answer = callRoute(ending);
    await until("the query to run", () => isRunning(mark));
    // Such a host ends all of it at once. Alone, the program of Plotgres would notice, and hand its work back.
    const { pid } = await howItRuns(ending);
    if (pid !== undefined) {
      process.kill(pid, "SIGKILL");
    }
    ending.process.kill("SIGKILL");
    await assert.rejects(answer);
    const open = () =>
      sql(
        "SELECT (SELECT count(*) FROM plotgres.schedule_runs WHERE ended_at IS NULL) || ' ' || (SELECT count(*) FROM plotgres.executions WHERE status = 'running')",
        database.name,
      );
    assert.equal(await open(), "1 1");
    // Until the lease ends, nobody can know that it is gone.
    const next = await start();
    assert.equal((await callRoute(next)).succeeded, 0);
    await sql(
      "UPDATE plotgres.schedules SET due_at = now() WHERE kind = 'question_result'; UPDATE plotgres.executions SET last_seen_at = now() - interval '1 hour' WHERE status = 'running'",
      database.name,
    );
    assert.equal((await callRoute(await start())).succeeded, 1);
    assert.equal(await open(), "0 0");
    assert.equal(
      await sql("SELECT failures FROM plotgres.schedule_runs ORDER BY started_at DESC LIMIT 1", database.name),
      "1",
    );
  });

  test("goes on after its connections were forgotten without a word", async (context) => {
    // What a router does with a connection that is quiet for too long: neither side hears of it.
    const sockets: Socket[] = [];
    const router = createServer((from) => {
      const to = connectTo(Number(postgres.port), postgres.hostname);
      sockets.push(from, to);
      from
        .on("error", () => undefined)
        .pipe(to.on("error", () => undefined))
        .pipe(from);
    }).listen(0, "127.0.0.1");
    context.after(() => {
      router.close();
      for (const socket of sockets) {
        socket.destroy();
      }
    });
    await once(router, "listening");
    const address = new URL(database.url);
    address.host = `127.0.0.1:${String((router.address() as { port: number }).port)}`;
    const application = await start({ FREEZE: "true", PLOTGRES_DATABASE_URL: address.href });
    const person = new Person(application.origin + path);
    await wake(application);
    await person.get("POST", "/api/session", { email, password });
    await until("the process to stand still", () => isStopped(application));
    for (const socket of sockets) {
      socket.unpipe();
      socket.pause();
    }
    await wake(application);
    const begin = performance.now();
    assert.equal((await person.get("GET", "/api/account")).email, email);
    assert.ok(performance.now() - begin < 20_000, `it took ${String(performance.now() - begin)} ms`);
  });

  test("says nothing about the secret", () => {
    for (const application of started) {
      assert.ok(!application.output().includes(cronSecret));
      assert.ok(logOf(application).length > 0);
    }
  });
});
