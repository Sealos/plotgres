// Updates an installation with data from one version of Plotgres to another, as people do, and looks whether everything is
// still there. CI does it from the last release to the image for amd64.
//
// usage: node scripts/test-update.mjs OLD_IMAGE NEW_IMAGE [POSTGRESQL...]
//
// The versions of PostgreSQL are 14 and 19 if none is given. What the old version gets has to be something that the last
// release knows. Needs Docker, and nothing from npm.
import { execFileSync } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { readFileSync } from "node:fs";
import { isDeepStrictEqual } from "node:util";
import { setTimeout as sleep } from "node:timers/promises";

const [before, after, ...given] = process.argv.slice(2);
if (after === undefined) throw new Error("usage: node scripts/test-update.mjs OLD_IMAGE NEW_IMAGE [POSTGRESQL...]");
const versions = given.length > 0 ? given : ["14", "19"];

const docker = (...parts) =>
  execFileSync("docker", parts, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"], maxBuffer: 1 << 28 });
const newKey = () => randomBytes(32).toString("base64");
const ada = { email: "ada@example.com", password: "made-up password" };
const bo = { email: "bo@example.com", password: "another made-up password" };

/** 0.10.0 is after 0.9.1. */
const isAfter = (a, b) => a.localeCompare(b, "en", { numeric: true }) > 0;

let failures = 0;
function check(what, good, detail) {
  console.log(`${good ? "ok   " : "FAIL "} ${what}`);
  if (!good) {
    failures++;
    if (detail !== undefined) console.log(`      ${typeof detail === "string" ? detail : JSON.stringify(detail)}`);
  }
}

/** Where kept has something else than found, or undefined. A new version may say more than an old one, but nothing else. */
function difference(kept, found, path = "") {
  if (typeof kept !== "object" || kept === null || typeof found !== "object" || found === null) {
    return isDeepStrictEqual(kept, found)
      ? undefined
      : `${path || "it"} is ${JSON.stringify(found)}, and was ${JSON.stringify(kept)}`;
  }
  if (Array.isArray(kept) && kept.length !== found.length)
    return `${path} has ${found.length} entries, and had ${kept.length}`;
  for (const key of Object.keys(kept)) {
    const problem = difference(kept[key], found[key], `${path}/${key}`);
    if (problem !== undefined) return problem;
  }
  return undefined;
}

class Installation {
  constructor(postgres) {
    this.name = `${process.env.DOCKER_PREFIX ?? "plotgres-dev"}-update-${process.pid}-${postgres}`;
    this.database = `${this.name}-postgres`;
    this.server = `${this.name}-server`;
    this.settings = {
      PLOTGRES_DATABASE_URL: `postgres://plotgres:plotgres@${this.database}/plotgres?sslmode=disable`,
      PLOTGRES_ENCRYPTION_KEY: newKey(),
    };
    this.postgres = postgres;
  }

  async prepare() {
    docker("network", "create", this.name);
    docker(
      "run",
      "--detach",
      "--name",
      this.database,
      "--network",
      this.name,
      "--env",
      "POSTGRES_USER=plotgres",
      "--env",
      "POSTGRES_PASSWORD=plotgres",
      `postgres:${this.postgres}-alpine`,
    );
    // The image starts PostgreSQL twice, and only the second one listens to the network.
    await this.until("PostgreSQL", () => {
      docker("exec", this.database, "pg_isready", "--host", "127.0.0.1", "--username", "plotgres");
      return true;
    });
    this.sql("plotgres", "CREATE DATABASE shop");
    this.sql(
      "shop",
      "CREATE TABLE orders (id int PRIMARY KEY, country text, total numeric); INSERT INTO orders SELECT i, (ARRAY['DE', 'IT', 'SE'])[1 + i % 3], i * 1.5 FROM generate_series(1, 30) i;" +
        " CREATE ROLE reader LOGIN PASSWORD 'made-up'; GRANT SELECT ON orders TO reader",
    );
  }

  sql(database, text) {
    return docker(
      "exec",
      this.database,
      "psql",
      "--host",
      "127.0.0.1",
      "--username",
      "plotgres",
      "--dbname",
      database,
      "--no-align",
      "--tuples-only",
      "--set",
      "ON_ERROR_STOP=1",
      "--command",
      text,
    ).trim();
  }

  /** Everything that Plotgres has stored, in a few letters. A dump of newer versions has a random word in it. */
  fingerprint() {
    const dump = docker(
      "exec",
      this.database,
      "pg_dump",
      "--host",
      "127.0.0.1",
      "--username",
      "plotgres",
      "--schema",
      "plotgres",
      "plotgres",
    );
    return createHash("sha256")
      .update(dump.replace(/^\\(un)?restrict .*$/gm, ""))
      .digest("hex");
  }

  async until(what, done) {
    let problem;
    for (const end = Date.now() + 90_000; Date.now() < end; await sleep(250)) {
      try {
        if (await done()) return;
      } catch (error) {
        problem = error;
      }
    }
    throw new Error(`${what} is not there after 90 seconds: ${problem?.message ?? ""}\n${this.logs()}`);
  }

  logs() {
    try {
      return execFileSync("sh", ["-c", `docker logs --tail 40 ${this.server} 2>&1`], { encoding: "utf8" });
    } catch {
      return "";
    }
  }

  /** Starts a version, and returns how it ended if it did, with what it said. */
  async start(image, changes = {}) {
    this.stop();
    const settings = Object.entries({ ...this.settings, ...changes }).filter(([, value]) => value !== undefined);
    docker(
      "run",
      "--detach",
      "--name",
      this.server,
      "--network",
      this.name,
      "--publish",
      "127.0.0.1::8080",
      ...settings.flatMap(([name, value]) => ["--env", `${name}=${value}`]),
      image,
    );
    let ended;
    await this.until("Plotgres", async () => {
      const [state, code] = docker("inspect", "--format", "{{.State.Status}} {{.State.ExitCode}}", this.server)
        .trim()
        .split(" ");
      if (state === "exited") {
        ended = { code: Number(code), said: this.logs() };
        return true;
      }
      this.url = `http://${docker("port", this.server, "8080/tcp").split("\n")[0]}`;
      return (await fetch(`${this.url}/readyz`)).status === 200;
    });
    return ended;
  }

  stop() {
    try {
      docker("stop", this.server);
      docker("rm", this.server);
    } catch {
      /* There is none yet. */
    }
  }

  remove() {
    for (const command of [
      ["rm", "--force", "--volumes", this.server, this.database],
      ["network", "rm", this.name],
    ]) {
      try {
        docker(...command);
      } catch {
        /* It was not made. */
      }
    }
  }

  async ask(cookie, method, path, body) {
    const response = await fetch(this.url + path, {
      method,
      headers: { "content-type": "application/json", cookie: cookie ?? "" },
      ...(body && { body: JSON.stringify(body) }),
      signal: AbortSignal.timeout(60_000),
    });
    const text = await response.text();
    return { status: response.status, text, cookie: response.headers.get("set-cookie")?.split(";")[0] };
  }

  async get(cookie, method, path, body) {
    const answer = await this.ask(cookie, method, path, body);
    if (answer.status >= 300) throw new Error(`${method} ${path} answers ${answer.status}: ${answer.text}`);
    return answer.text === "" ? undefined : JSON.parse(answer.text);
  }

  async signIn(who) {
    const { status, cookie, text } = await this.ask(undefined, "POST", "/api/session", who);
    if (status !== 200) throw new Error(`${who.email} cannot sign in: ${status} ${text}`);
    return cookie;
  }

  /** The rows of a saved question, which needs the password of the connection. Otherwise the answer that has none. */
  async rows(cookie, path) {
    const { status, text } = await this.ask(cookie, "POST", `${path}/run`, {});
    const lines = text.trimEnd().split("\n");
    // An error can come after the first rows. The last line says how it ended.
    const { row_count: count, error } = status === 200 ? JSON.parse(lines.at(-1)) : {};
    return count === undefined || error ? [`${status} ${text}`] : lines.filter((line) => line.startsWith("["));
  }
}

/** What people make. Returns where it is. */
async function fill(plotgres) {
  const token = /"setup_token":"([^"]+)"/.exec(plotgres.logs())?.[1];
  const { cookie } = await plotgres.ask(undefined, "POST", "/api/setup", { token, name: "Ada", ...ada });
  const create = async (path, body) => (await plotgres.get(cookie, "POST", path, body)).id;
  await plotgres.get(cookie, "POST", "/api/users", { name: "Bo", role: "viewer", ...bo });
  const connection = await create("/api/connections", {
    name: "Shop",
    host: plotgres.database,
    port: 5432,
    database: "shop",
    username: "reader",
    password: "made-up",
    tls_mode: "disable",
    ca_certificate: "",
    max_connections: 5,
    statement_timeout_seconds: 30,
    row_limit: 1000,
    byte_limit_megabytes: 10,
    time_zone: "Europe/Rome",
    default_access: "view",
    expose_user_identity: false,
  });
  const question = await create("/api/questions", {
    connection_id: connection,
    name: "Orders per country",
    description: "Of all time",
    kind: "sql",
    parameters: [],
    visualization: { type: "table" },
    sql: "SELECT country, count(*) AS n, sum(total) AS total FROM orders GROUP BY country ORDER BY country",
  });
  const dashboard = await create("/api/dashboards", {
    name: "Sales",
    description: "",
    cards: [{ kind: "question", question_id: question, x: 0, y: 0, width: 6, height: 4 }],
  });
  const alert = await create(`/api/questions/${question}/alerts`, {
    name: "Many orders",
    condition: { kind: "above", column: "n", upper: "5" },
    schedule: { frequency: "interval", interval_minutes: 60 },
    repeat: { kind: "once" },
    include: { question: false, condition: false, value: false },
    destinations: [],
  });
  return {
    cookie,
    question,
    paths: [
      "/api/account",
      "/api/users",
      `/api/connections/${connection}`,
      `/api/questions/${question}`,
      `/api/dashboards/${dashboard}`,
      `/api/alerts/${alert}`,
    ],
  };
}

let current;

async function test(postgres) {
  console.log(`-- ${before} to ${after}, PostgreSQL ${postgres}`);
  const plotgres = new Installation(postgres);
  current = plotgres;
  try {
    await plotgres.prepare();
    if (await plotgres.start(before)) throw new Error(`The old version does not start:\n${plotgres.logs()}`);
    const { cookie, question, paths } = await fill(plotgres);
    // Plotgres looks at the rights of a new connection in the background.
    await plotgres.until(
      "The check of the rights",
      async () =>
        (
          await plotgres.get(
            cookie,
            "GET",
            paths.find((path) => path.includes("connections")),
          )
        ).rights_check?.checked_at !== null,
    );
    const kept = new Map();
    for (const path of paths) kept.set(path, await plotgres.get(cookie, "GET", path));
    const rows = await plotgres.rows(cookie, `/api/questions/${question}`);
    check("the old version has the data", rows.length === 3 && rows[0].includes("DE"), rows);
    plotgres.stop();
    const stored = plotgres.fingerprint();
    const migrations = () => Number(plotgres.sql("plotgres", "SELECT count(*) FROM plotgres.schema_migrations"));
    const known = migrations();

    for (const [what, changes, name] of [
      ["without the encryption key", { PLOTGRES_ENCRYPTION_KEY: undefined }, "PLOTGRES_ENCRYPTION_KEY"],
      [
        "with half an encryption key",
        { PLOTGRES_ENCRYPTION_KEY: plotgres.settings.PLOTGRES_ENCRYPTION_KEY.slice(0, 20) },
        "PLOTGRES_ENCRYPTION_KEY",
      ],
      ["with a wrong public address", { PLOTGRES_PUBLIC_URL: "plotgres" }, "PLOTGRES_PUBLIC_URL"],
    ]) {
      const ended = await plotgres.start(after, changes);
      check(
        `${what}, the new version does not start, and names the setting`,
        ended?.code === 1 && ended.said.includes(name),
        ended ?? "It started.",
      );
      check(`${what}, the database is as it was`, plotgres.fingerprint() === stored);
    }

    // It is a valid key, so the server starts and updates the tables, and cannot read what is encrypted.
    let ended = await plotgres.start(after, { PLOTGRES_ENCRYPTION_KEY: newKey() });
    check("with another encryption key, the new version starts", ended === undefined, ended);
    console.log(`      with ${migrations() - known} new migrations`);
    if (ended !== undefined) return;
    const [refused = "no rows"] = await plotgres.rows(cookie, `/api/questions/${question}`);
    check(
      "with another encryption key, it cannot read the password of the connection",
      refused.startsWith("409 ") && refused.includes('"password_unreadable"'),
      refused,
    );

    ended = await plotgres.start(after);
    check("with the right key, it starts", ended === undefined, ended);
    if (ended !== undefined) return;
    const lookAgain = async (when) => {
      for (const [path, was] of kept) {
        const problem = difference(was, await plotgres.get(cookie, "GET", path));
        check(`${when}, ${path.replace(/[0-9a-f-]{36}/, "…")} is as it was`, problem === undefined, problem);
      }
      const found = await plotgres.rows(cookie, `/api/questions/${question}`);
      check(`${when}, the question has the same rows`, isDeepStrictEqual(found, rows), found);
    };
    await lookAgain("after the update");
    // Last, because it changes when they signed in.
    for (const who of [ada, bo])
      check(
        `${who.email} signs in with the password`,
        await plotgres.signIn(who).then(
          () => true,
          () => false,
        ),
      );
    check(
      "a wrong password is still wrong",
      (await plotgres.ask(undefined, "POST", "/api/session", { ...ada, password: "wrong" })).status === 401,
    );
  } finally {
    plotgres.remove();
    current = undefined;
  }
}

// Nothing stays on this computer, also if somebody stops it.
process.on("exit", () => {
  current?.remove();
});
for (const signal of ["SIGINT", "SIGTERM"]) process.on(signal, () => process.exit(1));
// An old version that is built again, or a fork that is behind. Nobody updates to an older version.
const [released, ours] = [
  docker("run", "--rm", before, "version").trim(),
  JSON.parse(readFileSync(new URL("../.github/release-please-manifest.json", import.meta.url), "utf8"))["."],
];
if (isAfter(released, ours)) {
  console.log(`${before} is ${released}, which is newer than ${ours} here, so there is no update to test.`);
  process.exit();
}
for (const postgres of versions) await test(postgres);
console.log(failures === 0 ? "All checks passed." : `${failures} checks failed.`);
process.exitCode = failures === 0 ? 0 : 1;
