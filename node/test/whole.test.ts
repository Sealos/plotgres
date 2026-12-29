/* Plotgres in one process from the setup to its end, with everything that it connects to outside. */
import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { readFileSync } from "node:fs";
import { type IncomingMessage, request as httpRequest } from "node:http";
import { createConnection, type Socket } from "node:net";
import { join } from "node:path";
import { after, before, describe, test } from "node:test";
import { createServer as createTLSServer, type Server } from "node:tls";

import { type Application, connect, encryptionKey, howItRuns, isRunning, logOf, makeReader, newDatabase, password, Person, run, setUp, sql, startApplication, target, until } from "./support.ts";

const { TEST_CERTIFICATES: certificates = "", TEST_OIDC_ISSUER: issuer = "", TEST_PORT: port = "", TEST_PATH: path = "" } = process.env;
const authority = join(certificates, "authority.pem");

/** An email server with TLS that keeps what it gets. */
async function startMailServer(): Promise<{ server: Server; port: number; mails: string[] }> {
  const mails: string[] = [];
  const server = createTLSServer({ key: readFileSync(join(certificates, "server.key")), cert: readFileSync(join(certificates, "server.pem")) }, (socket) => {
    let text = "";
    let isMessage = false;
    socket.on("error", () => undefined);
    socket.write("220 localhost\r\n");
    socket.setEncoding("utf8").on("data", (part: string) => {
      text += part;
      for (let end: number; (end = text.indexOf(isMessage ? "\r\n.\r\n" : "\r\n")) >= 0;) {
        const line = text.slice(0, end);
        text = text.slice(end + (isMessage ? 5 : 2));
        if (isMessage) {
          mails.push(line);
          isMessage = false;
          socket.write("250 taken\r\n");
        } else if (line === "DATA") {
          isMessage = true;
          socket.write("354 go on\r\n");
        } else {
          socket.write(line === "QUIT" ? "221 bye\r\n" : "250 ok\r\n");
        }
      }
    });
  }).listen(0, "127.0.0.1");
  await once(server, "listening");
  return { server, port: (server.address() as { port: number }).port, mails };
}

/** That of the application and of the program, in megabytes, or always 0 where nothing tells it so simply. */
async function memoryOf(application: Application): Promise<number> {
  const { pid } = await howItRuns(application);
  return process.platform !== "linux" ? 0 : [application.process.pid, ...(pid === undefined ? [] : [pid])]
    .reduce<number>((sum, one) => sum + Number(/VmRSS:\s+(\d+)/.exec(readFileSync(`/proc/${String(one)}/status`, "utf8"))?.[1]) / 1000, 0);
}

/** Signs in at the test provider, and returns what it sends back to Plotgres. */
async function approve(address: string, email: string) {
  const cookies = new Map<string, string>();
  const go = async (url: string, init: RequestInit = {}): Promise<Response> => {
    const response = await fetch(url, { ...init, redirect: "manual", headers: { Cookie: [...cookies].map((pair) => pair.join("=")).join("; "), ...init.headers as object } });
    for (const cookie of response.headers.getSetCookie()) {
      const [, name = "", value = ""] = /^([^=]+)=([^;]*)/.exec(cookie) ?? [];
      cookies.set(name, value);
    }
    const location = response.headers.get("Location");
    return location === null || new URL(location, url).origin !== new URL(issuer).origin ? response : go(new URL(location, url).href);
  };
  const form = await go(address);
  assert.match(await form.text(), /name="password"/);
  const answer = await go(form.url, { method: "POST", headers: { "Content-Type": "application/x-www-form-urlencoded" }, body: new URLSearchParams({ login: email, password: "made-up password" }).toString() });
  const { searchParams } = new URL(answer.headers.get("Location") ?? "");
  return { code: searchParams.get("code"), state: searchParams.get("state") };
}

describe("the whole of Plotgres", () => {
  let application: Application;
  let ada: Person;
  let connection: string;
  let mail: Awaited<ReturnType<typeof startMailServer>>;
  let database: Awaited<ReturnType<typeof newDatabase>>;
  let environment: Record<string, string>;
  const start = (more: Record<string, string> = {}) => startApplication(["apps/whole.js"], { ...environment, ...more }, { path, port: Number(port) });

  before(async () => {
    await makeReader();
    mail = await startMailServer();
    database = await newDatabase();
    environment = {
      // With TLS, and an authority that only this variable names.
      PLOTGRES_DATABASE_URL: database.url.replace("sslmode=disable", "sslmode=verify-full"), NODE_EXTRA_CA_CERTS: authority,
      PLOTGRES_SMTP_HOST: "localhost", PLOTGRES_SMTP_PORT: String(mail.port), PLOTGRES_SMTP_TLS: "tls", PLOTGRES_SMTP_FROM: "plotgres@example.com",
      PLOTGRES_OIDC_ISSUER: issuer, PLOTGRES_OIDC_CLIENT_ID: "plotgres", PLOTGRES_OIDC_CLIENT_SECRET: "made-up-client-secret",
      PLOTGRES_OIDC_ALLOWED_DOMAINS: "example.org", PLOTGRES_OIDC_DEFAULT_ROLE: "viewer",
    };
    application = await start();
    ada = await setUp(application, path);
    connection = await connect(ada, "Shop");
  });
  after(async () => {
    await application.stop();
    mail.server.close();
  });

  test("says where it keeps its data, and no secret", () => {
    const [line] = logOf(application).filter(({ msg }) => msg === "Plotgres keeps its data in this database");
    assert.deepEqual([line?.database, line?.schema], [database.name, "plotgres"]);
    for (const secret of [encryptionKey, "made-up-client-secret", "secret-of-the-application", ":made-up@"]) {
      assert.ok(!application.output().includes(secret), `${secret} is in the log`);
    }
  });

  test("connects with TLS, with an authority of its own or that of Node", async () => {
    const encrypted = "SELECT ssl FROM pg_stat_ssl WHERE pid = pg_backend_pid()";
    for (const [name, more] of Object.entries({
      "with its own authority": { tls_mode: "verify-full", ca_certificate: readFileSync(authority, "utf8") },
      "with that of Node": { tls_mode: "verify-full" },
    })) {
      assert.deepEqual((await run(ada, await connect(ada, name, { ...more, host: "localhost" }), encrypted))[1], ["t"]);
    }
    assert.deepEqual((await run(ada, connection, encrypted))[1], ["f"]);
    const wrongName = await ada.ask("POST", "/api/connections/test", target("Another name", { host: "127.0.0.1", tls_mode: "verify-full" }));
    assert.match(wrongName.text, /TLS/);
  });

  test("follows the policy for addresses", async () => {
    for (const host of ["169.254.169.254", "0.0.0.0", "::ffff:169.254.169.254"]) {
      const { status, text } = await ada.ask("POST", "/api/connections/test", target("Refused", { host }));
      assert.match(text, /not_allowed|not allowed/, `${host}: ${String(status)} ${text}`);
    }
  });

  test("explains a connection that does not work", async () => {
    const attempt = async (host: string, to: number) => (await ada.ask("POST", "/api/connections/test", target("Broken", { host, port: to }))).text;
    assert.match(await attempt("127.0.0.1", 1), /does not accept connections on this port/);
    assert.match(await attempt("missing.invalid", 5432), /cannot be resolved/);
  });

  test("answers a question", async () => {
    const { id } = await ada.get<{ id: string }>("POST", "/api/questions", {
      connection_id: connection, name: "Answer", description: "", kind: "sql", sql: "SELECT 6 * 7 AS answer", parameters: [], visualization: { type: "table" },
    });
    assert.match((await ada.ask("POST", `/api/questions/${id}/run`, {})).text, /^\["42"\]$/m);
    // One of many time zones, whose names Go has from the program.
    assert.deepEqual((await run(ada, await connect(ada, "Far away", { time_zone: "Pacific/Chatham" }), "SELECT current_setting('TimeZone')"))[1], ["Pacific/Chatham"]);
  });

  test("waits for a slow reader, and holds little of a large result", async () => {
    const mark = `slow_${randomUUID().slice(0, 8)}`;
    const before = await memoryOf(application);
    // Not with fetch, which reads on whether somebody wants it or not.
    const request = httpRequest(`${ada.base}/api/connections/${connection}/run`, { method: "POST", headers: { Cookie: ada.cookie, "Content-Type": "application/json" } });
    request.end(JSON.stringify({ sql: `SELECT repeat('${mark}', 80) FROM generate_series(1, 150000)` }));
    const [response] = await once(request, "response") as [IncomingMessage];
    let received = (await once(response, "data") as [Buffer])[0].length;
    response.pause();
    await new Promise((resolve) => setTimeout(resolve, 2000));
    assert.ok(await isRunning(mark), "PostgreSQL has sent everything already, so something holds it");
    const grown = await memoryOf(application) - before;
    assert.ok(grown < 60, `the memory grew by ${String(grown)} MB`);
    for await (const part of response as AsyncIterable<Buffer>) {
      received += part.length;
    }
    assert.ok(received > 150_000 * 80 * mark.length);
  });

  test("refuses to guess passwords, by the address of who tries", async () => {
    const attempt = (from: Person) => from.ask<{ error: { code: string } }>("POST", "/api/session", { email: `${randomUUID()}@example.com`, password: "wrong" });
    // Forged addresses do not help, because no proxy is trusted.
    for (let i = 0; i < 20; i++) {
      assert.equal((await attempt(new Person(ada.base, { "X-Forwarded-For": `203.0.113.${String(i)}` }))).status, 401);
    }
    const refused = await until("the limit", async () => {
      const answer = await attempt(new Person(ada.base, { "X-Forwarded-For": "203.0.113.99" }));
      return answer.status === 429 && answer;
    });
    assert.ok(Number(refused.headers.get("Retry-After")) > 0);
  });

  test("believes a proxy that it was told about", async () => {
    await application.stop();
    application = await start({ PLOTGRES_TRUSTED_PROXIES: "127.0.0.1" });
    const attempt = (address: string) => new Person(ada.base, { "X-Forwarded-For": address }).ask("POST", "/api/session", { email: "nobody@example.com", password: "wrong" });
    assert.equal((await attempt("203.0.113.99, 198.51.100.7")).status, 401);
    const seen = await until("the line in the log", () => logOf(application).findLast(({ status, route }) => status === 401 && route === "POST /api/session"));
    assert.equal(seen.client_ip, "198.51.100.7");
  });

  test("shows a dashboard to whoever has a public link", async () => {
    await ada.get("PUT", "/api/sharing", { enabled: true });
    const { id: folder } = await ada.get<{ id: string }>("POST", "/api/folders", { name: "For everyone" });
    const { id: question } = await ada.get<{ id: string }>("POST", "/api/questions", {
      connection_id: connection, name: "Numbers", description: "", kind: "sql", sql: "SELECT 123 AS number", parameters: [], visualization: { type: "table" }, folder_id: folder,
    });
    const { id: dashboard } = await ada.get<{ id: string }>("POST", "/api/dashboards", {
      name: "Numbers", description: "", folder_id: folder, cards: [{ kind: "question", question_id: question, title: "", x: 0, y: 0, width: 6, height: 5 }],
    });
    const { token } = await ada.get<{ token: string }>("POST", `/api/dashboards/${dashboard}/share-links`, { show_lists: false });
    const visitor = new Person(ada.base, { "Plotgres-Link": token });
    const shown = await visitor.ask("GET", "/api/public/dashboard");
    assert.equal(shown.status, 200, shown.text);
    assert.match(shown.text, /Numbers/);
    const key = /"key":"([^"]+)"/.exec(shown.text)?.[1] ?? "";
    assert.match((await visitor.ask("POST", `/api/public/cards/${key}/run`, { version: shown.body.version })).text, /^\["123"\]$/m);
    assert.equal((await new Person(ada.base, { "Plotgres-Link": "x".repeat(43) }).ask("GET", "/api/public/dashboard")).status, 404);
  });

  test("sends an email with TLS", async () => {
    const answer = await ada.ask("POST", "/api/email/test");
    assert.equal(answer.status, 204, answer.text);
    assert.match(await until("the email", () => mail.mails[0]), /To: .*ada@example\.com/);
  });

  test("lets people sign in with OpenID Connect", async () => {
    const nele = new Person(ada.base);
    const { url } = await nele.get<{ url: string }>("POST", "/api/sign-in/oidc", { return_to: "/questions" });
    const { code, state } = await approve(url, "nele@example.org");
    const done = await nele.ask("POST", "/api/sign-in/oidc/complete", { code, state });
    assert.equal(done.status, 200, done.text);
    assert.equal((await nele.get("GET", "/api/account")).name, "Nele Newcomer");
  });

  test("does not lose its place with many connections", async () => {
    const before = await memoryOf(application);
    for (let round = 0; round < 40; round++) {
      await Promise.all(Array.from({ length: 10 }, () => ada.ask("POST", "/api/connections/test", target("Tested", round % 2 === 0 ? { port: 1 } : {}))));
    }
    const grown = await memoryOf(application) - before;
    assert.ok(grown < 80, `the memory grew by ${String(grown)} MB`);
    await until("the connections to end", async () => Number(await sql("SELECT count(*) FROM pg_stat_activity WHERE usename = 'plotgres_reader'")) <= 10);
  });

  test("is not on the network itself", async () => {
    // The server listens on 127.0.0.1:8080, but only inside of the program.
    const reached = await new Promise<boolean>((resolve) => {
      const socket: Socket = createConnection({ port: 8080, host: "127.0.0.1" }, () => {
        socket.end("GET /healthz HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n");
        socket.setEncoding("utf8").on("data", (text: string) => { resolve(text.includes("X-Request-Id")); }).on("end", () => { resolve(false); });
      }).on("error", () => { resolve(false); });
    });
    assert.equal(reached, false);
  });

  test("works several times on one database", async () => {
    const second = await startApplication(["apps/whole.js"], environment, { path });
    const other = new Person(second.origin + path);
    await other.get("POST", "/api/session", { email: "ada@example.com", password });
    const { connections } = await other.get<{ connections: { id: string }[] }>("GET", "/api/connections");
    assert.ok(connections.some(({ id }) => id === connection));
    // A session of the one is known to the other, and ends in both.
    await other.get("DELETE", "/api/session");
    assert.equal(await second.stop(), 0);
  });

  test("lets requests end when it closes, answers 503 afterwards, and starts again", async () => {
    const mark = `closing_${randomUUID().slice(0, 8)}`;
    const answer = ada.ask("POST", `/api/connections/${connection}/run`, { sql: `SELECT pg_sleep(2), 'done' AS ${mark}` });
    await until("the query to run", () => isRunning(mark));
    const closed = new Promise<number>((resolve) => {
      application.process.on("message", (message: { closed?: number }) => {
        if (message.closed !== undefined) {
          resolve(message.closed);
        }
      });
    });
    application.process.send({ close: true });
    assert.equal((await until("the end to begin", async () => {
      const { status } = await fetch(`${ada.base}/healthz`);
      return status === 503 && { status };
    })).status, 503);
    assert.match((await answer).text, /"done"/);
    const time = await closed;
    assert.ok(time < 8000, `it took ${String(time)} ms`);
    assert.equal(await application.stop(), 0);

    application = await start();
    assert.equal((await ada.get("GET", "/api/account")).email, "ada@example.com");
    assert.deepEqual((await run(ada, connection, "SELECT 1"))[1], ["1"]);
  });
});
