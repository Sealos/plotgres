/* The same short check for an application with each framework. */
import assert from "node:assert/strict";
import { after, before, describe, test } from "node:test";

import {
  afterTooLarge,
  type Application,
  connect,
  howItRuns,
  isRunning,
  logOf,
  makeReader,
  newDatabase,
  password,
  Person,
  programEnds,
  run,
  runsAs,
  setUp,
  startApplication,
  until,
} from "./support.ts";

export interface Framework {
  name: string;
  /** What Node runs. */
  command: readonly string[];
  cwd?: string;
  environment?: Record<string, string>;
  /** It tells nobody the address of the client. */
  hasNoAddress?: boolean;
  /** Nothing in it closes Plotgres. */
  isNotClosed?: boolean;
}

/** The path below which the applications have Plotgres. */
export const path = process.env.TEST_PATH ?? "";

export function check({ name, command, cwd, environment = {}, hasNoAddress = false, isNotClosed = false }: Framework) {
  describe(name, () => {
    let application: Application;
    let ada: Person;
    let connection: string;

    before(async () => {
      await makeReader();
      application = await startApplication(
        command,
        { PLOTGRES_DATABASE_URL: (await newDatabase()).url, ...environment },
        { path, ...(cwd === undefined ? {} : { cwd }) },
      );
      ada = await setUp(application, path);
      connection = await connect(ada, "Example");
    });
    after(async () => {
      await application.stop();
    });

    test("runs as it should", async () => {
      assert.equal((await howItRuns(application)).runs_as, runsAs);
    });

    test("shows the page and its files", async () => {
      const page = await ada.ask("GET", "/");
      assert.equal(page.status, 200);
      assert.match(page.headers.get("Content-Type") ?? "", /^text\/html/);
      assert.match(page.headers.get("Content-Security-Policy") ?? "", /default-src 'none'/);
      const [script = ""] = /(?<=src=")[^"]*\/assets\/[^"]+\.js/.exec(page.text) ?? [];
      const file = await fetch(new URL(script, `${ada.base}/`));
      assert.equal(file.status, 200);
      assert.match(file.headers.get("Content-Type") ?? "", /javascript/);
      assert.ok((await file.text()).length > 100);
      const again = await fetch(file.url, { headers: { "If-None-Match": file.headers.get("ETag") ?? "" } });
      assert.equal(again.status, 304);
      const head = await fetch(file.url, { method: "HEAD" });
      assert.deepEqual([head.status, await head.text()], [200, ""]);
    });

    test("keeps who is signed in with a cookie, and ends that", async () => {
      const again = new Person(ada.base);
      assert.equal((await again.ask("GET", "/api/account")).status, 401);
      const answer = await again.ask("POST", "/api/session", { email: "ada@example.com", password });
      assert.match(answer.headers.getSetCookie().join("\n"), /HttpOnly/);
      assert.equal((await again.get("GET", "/api/account")).email, "ada@example.com");
      assert.equal((await again.ask("DELETE", "/api/session")).status, 204);
      assert.equal((await again.ask("GET", "/api/account")).status, 401);
    });

    test("streams a result", async () => {
      const response = await ada.send("POST", `/api/connections/${connection}/run`, {
        sql: "SELECT i, repeat('x', 1000) FROM generate_series(1, 20000) i, LATERAL (SELECT pg_sleep(CASE WHEN i = 19000 THEN 1 ELSE 0 END)) s",
      });
      const parts: number[] = [];
      let text = "";
      for await (const part of response.body?.pipeThrough(new TextDecoderStream()) ?? []) {
        parts.push(performance.now());
        text += part;
      }
      assert.ok((parts.at(-1) ?? 0) - (parts[0] ?? 0) > 500, "the whole result came at once");
      const lines = text.trimEnd().split("\n");
      assert.equal(lines.filter((line) => line.startsWith("[")).length, 20_000);
      assert.match(lines.at(-1) ?? "", /"row_count":20000/);
    });

    test("takes a body, also a large one", async () => {
      const text = "é".repeat(90_000);
      const [, row] = await run(ada, connection, `SELECT length('${text}')`);
      assert.deepEqual(row, ["90000"]);
      const tooLarge = await ada
        .ask<{ error: { code: string } }>("POST", `/api/connections/${connection}/run`, { sql: "x".repeat(30_000_000) })
        .catch((error: unknown) => error);
      // Node refuses to go on writing if the server closes the connection first.
      assert.ok(
        tooLarge instanceof Error || tooLarge instanceof TypeError || (tooLarge as { status: number }).status === 413,
        JSON.stringify(tooLarge).slice(0, 300),
      );
    });

    test("goes on after a body that is too large, on the same connection", async () => {
      const seen = await afterTooLarge(ada, connection);
      // It can also end the connection, but must not let the next request wait.
      assert.match(seen[0] ?? "", /^HTTP\/1\.1 413/, seen.join(", "));
      assert.ok(
        seen.some((line) => line.startsWith("HTTP/1.1 200")) ||
          seen.some(
            (line) =>
              !line.startsWith("HTTP") && !line.startsWith("nothing") && Number(/ (\d+) ms/.exec(line)?.[1]) < 3000,
          ),
        seen.join(", "),
      );
    });

    test("cancels a query when the client goes away", async () => {
      const mark = `cancelled_${name.replace(/\W/g, "_")}`;
      const controller = new AbortController();
      const answer = ada
        .send(
          "POST",
          `/api/connections/${connection}/run`,
          { sql: `SELECT pg_sleep(60) AS ${mark}` },
          controller.signal,
        )
        .then((response) => response.text());
      await until("the query to run", () => isRunning(mark));
      controller.abort();
      await assert.rejects(answer);
      await until("the query to end", async () => !(await isRunning(mark)));
    });

    test("leaves the rest to the application", async () => {
      const sent = { a: [1, 2, 3] };
      const asked: string[] = [];
      const ask = async (address: string, init?: RequestInit) => {
        const began = performance.now();
        try {
          return await fetch(application.origin + address, init);
        } catch (error) {
          throw new Error(
            `${address} failed after ${String(Math.round(performance.now() - began))} ms, after ${asked.join(", ") || "nothing else"}`,
            { cause: error },
          );
        } finally {
          asked.push(address);
        }
      };
      const echo = await ask("/echo", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(sent),
      });
      if (path === "") {
        return; // Then everything is for Plotgres.
      }
      assert.deepEqual(await echo.json(), sent);
      const elsewhere = await ask("/elsewhere");
      // Not on yet, but it is Plotgres that says so.
      const description = await ask(`/.well-known/oauth-authorization-server${path}`);
      assert.ok(description.headers.has("X-Request-Id"), "the description for applications that sign in is missing");
      assert.deepEqual(
        [elsewhere.status, elsewhere.headers.get("Content-Security-Policy")?.includes("default-src 'none'") ?? false],
        [404, false],
      );
    });

    test("knows the address of the client, and does not believe others", async () => {
      const mallory = new Person(ada.base, {
        "X-Forwarded-For": "203.0.113.7",
        Forwarded: "for=203.0.113.7",
        "X-Real-IP": "203.0.113.7",
      });
      const { status } = await mallory.ask("POST", "/api/session", { email: "ada@example.com", password: "wrong" });
      assert.equal(status, 401);
      const seen = await until("the line in the log", () =>
        logOf(application).findLast((entry) => entry.route === "POST /api/session" && entry.status === 401),
      );
      assert.equal(seen.client_ip, hasNoAddress ? "192.0.2.1" : "127.0.0.1");
      assert.doesNotMatch(application.output(), /203\.0\.113\.7|secret-of-the-application/);
    });

    test("the application and Plotgres understand each other", () => {
      assert.doesNotMatch(application.output(), /A function that the application gave to Plotgres failed/);
    });

    test("ends with the application", async () => {
      const { pid } = await howItRuns(application);
      const code = await application.stop();
      if (pid !== undefined) {
        await programEnds(pid);
      }
      if (!isNotClosed) {
        assert.match(application.output(), /shutting down/);
        assert.ok(code === 0 || code === null, `it ended with code ${String(code)}`); // NestJS passes the signal on at the end.
      }
    });
  });
}
