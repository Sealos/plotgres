import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

import { check, path } from "./check.ts";
import { howItRuns, logOf, newDatabase, Person, startApplication, until } from "./support.ts";

for (const { name, command, environment } of [
  { name: "Express 5", command: ["apps/express.js"] },
  { name: "Express 4", command: ["apps/express.js"], environment: { EXPRESS: "express4" } },
  { name: "Express after other middleware", command: ["apps/late.js"] },
  { name: "node:http", command: ["apps/http.js"] },
  { name: "Fastify", command: ["apps/fastify.js"] },
  { name: "Koa", command: ["apps/koa.js"] },
  { name: "Hono", command: ["apps/hono.js"] },
]) {
  check({ name, command, ...(environment === undefined ? {} : { environment }) });
}

/** The address that Plotgres sees when a proxy on this machine sends these. */
async function seen(environment: Record<string, string>, forwarded: string, app = "express"): Promise<unknown> {
  const application = await startApplication(
    [`apps/${app}.js`],
    { PLOTGRES_DATABASE_URL: (await newDatabase()).url, ...environment },
    { path },
  );
  try {
    await new Person(application.origin + path, { "X-Forwarded-For": forwarded }).ask("POST", "/api/session", {
      email: "a@example.com",
      password: "wrong",
    });
    return (
      await until("the line in the log", () =>
        logOf(application).findLast(({ route }) => route === "POST /api/session"),
      )
    ).client_ip;
  } finally {
    await application.stop();
  }
}

test("a framework that believes everybody does not decide about the address", async () => {
  const forwarded = "203.0.113.99, 198.51.100.7"; // Only the last one is from the proxy.
  assert.equal(await seen({ PROXY: "loopback" }, forwarded), "198.51.100.7");
  assert.equal(await seen({ PROXY: "true" }, forwarded), "127.0.0.1");
  assert.equal(await seen({ PROXY: "true" }, forwarded, "fastify"), "127.0.0.1");
  assert.equal(await seen({ PROXY: "true", PLOTGRES_TRUSTED_PROXIES: "127.0.0.1" }, forwarded), "198.51.100.7");
});

test("a path that is not that of publicUrl is an error that names both", async () => {
  const application = startApplication(
    ["apps/express.js"],
    { PLOTGRES_DATABASE_URL: (await newDatabase()).url, MOUNT: "/other" },
    { path, isAnswer: async (origin) => (await fetch(`${origin}/other/readyz`)).status === 500 },
  );
  const { origin, stop } = await application;
  const answer = await fetch(`${origin}/other/`);
  assert.equal(answer.status, 500);
  assert.match(await answer.text(), /below the path \/other, but its publicUrl has /);
  await stop();
});

test("DEBUG=plotgres shows what is passed on, and the program does not get it", async () => {
  const application = await startApplication(
    ["apps/express.js"],
    { PLOTGRES_DATABASE_URL: (await newDatabase()).url, DEBUG: "express:none,plotgres" },
    { path },
  );
  try {
    await fetch(`${application.origin + path}/api/incoming-events/a-secret?b=a-secret`, { method: "POST" });
    const lines = await until("lines of the package and of the server", () => {
      const all = logOf(application).filter(({ level }) => level === "DEBUG");
      return (
        all.some(({ path: at }) => at === `${path}/api/incoming-events/...`) &&
        all.some(({ route }) => route !== undefined) &&
        all
      );
    });
    assert.ok(lines.some(({ path: at }) => at === (path || "/")));
    assert.doesNotMatch(application.output(), /a-secret/);
    const { pid } = await howItRuns(application);
    if (pid !== undefined && process.platform === "linux") {
      assert.doesNotMatch(readFileSync(`/proc/${String(pid)}/environ`, "latin1"), /DEBUG/);
    }
  } finally {
    await application.stop();
  }
});
