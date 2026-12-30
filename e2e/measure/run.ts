// Compares two versions of Plotgres with a large library: what a page loads, how often a card asks the database of
// Plotgres, and how both do when many people come at once. See docs/development.md.
//
// usage: make measure BEFORE=image AFTER=image [PARTS="pages cards crowd turns"]
//        make measure-browser BEFORE=image AFTER=image [PARTS="routes start board filter result slow"]
//
// Bytes, elements, files and round trips are the same on every computer. The times are not, so both versions take
// turns, and only the medians of the same run can be compared.
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { setTimeout } from "node:timers/promises";

import { chromium } from "@playwright/test";

import { browserParts, measureBrowser } from "./browser.ts";
import { cards, dashboards, people, questions, seed } from "./seed.ts";

const variable = (name: string, fallback: string) => {
  const value = process.env[name];
  return value === undefined || value === "" ? fallback : value;
};
const prefix = `${variable("DOCKER_PREFIX", "plotgres-dev")}-measure`;
const port = Number(variable("MEASURE_PORT", "8092"));
const parts = variable("PARTS", "pages cards crowd turns").split(" ");
const repeats = Number(variable("REPEATS", "5"));
/** The program of a browser, if that of Playwright is not installed. */
const browser = variable("BROWSER_PATH", "");
const password = "made-up password";
const key = randomBytes(32).toString("base64");

const docker = (...args: string[]) =>
  execFileSync("docker", args, { encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] });
const psql = (database: string, sql: string) =>
  execFileSync(
    "docker",
    ["exec", "-i", `${prefix}-postgres`, "psql", "-qAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", database],
    { encoding: "utf8", input: sql },
  );

const median = (values: readonly number[]) => [...values].sort((a, b) => a - b)[Math.floor(values.length / 2)] ?? NaN;

async function until(what: string, done: () => boolean | Promise<boolean>) {
  for (let left = 600; left > 0; left--) {
    try {
      if (await done()) {
        return;
      }
    } catch {
      /* Not yet. */
    }
    await setTimeout(200);
  }
  throw new Error(`${what} is not ready`);
}

/** The counting proxy, see proxy.ts. */
const proxy = async (path: string, method = "GET") =>
  (await fetch(`http://127.0.0.1:${String(port + 2)}${path}`, { method })).json() as Promise<Record<string, number>>;

class Version {
  readonly name: string;
  readonly image: string;
  readonly url: string;
  readonly counted: string;
  readonly container: string;
  cookie = "";
  connectionId = "";
  dashboard = { id: "", version: 0, cards: [] as { id: string }[] };

  constructor(name: string, image: string, index: number) {
    [this.name, this.image, this.url, this.counted, this.container] = [
      name,
      image,
      `http://localhost:${String(port + index)}`,
      String(6001 + index),
      `${prefix}-${name}`,
    ];
  }

  async send(method: string, path: string, body?: object, cookie = this.cookie): Promise<Response> {
    return fetch(this.url + path, {
      method,
      headers: { "Content-Type": "application/json", Cookie: cookie },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
  }

  async read<T>(method: string, path: string, body?: object): Promise<T> {
    const response = await this.send(method, path, body);
    if (!response.ok) {
      throw new Error(`${this.name}: ${method} ${path}: ${await response.text()}`);
    }
    return (await response.json()) as T;
  }

  async signIn(email: string): Promise<string> {
    const response = await this.send("POST", "/api/session", { email, password }, "");
    return response.headers.get("Set-Cookie")?.split(";")[0] ?? "";
  }

  async start() {
    psql("postgres", `CREATE DATABASE ${this.name}`);
    const database = `postgres://postgres:made-up@${prefix}-proxy:${this.counted}/${this.name}?sslmode=disable`;
    // One processor, as a small server has. A limit of the time alone would not hide the others.
    docker(
      "run",
      "--detach",
      "--name",
      this.container,
      "--network",
      prefix,
      "--cpuset-cpus",
      "0",
      "--memory",
      "1g",
      "--publish",
      `127.0.0.1:${new URL(this.url).port}:8080`,
      "--env",
      `PLOTGRES_DATABASE_URL=${database}`,
      "--env",
      `DATABASE_URL=${database}`, // Up to 0.7.0 it was the second one.
      "--env",
      `PLOTGRES_ENCRYPTION_KEY=${key}`,
      "--env",
      `PLOTGRES_PUBLIC_URL=${this.url}`,
      this.image,
    );
    await until(this.name, async () => (await fetch(`${this.url}/readyz`)).ok);
    const token = /"setup_token":"([^"]+)"/.exec(
      execFileSync("sh", ["-c", `docker logs ${this.container} 2>&1`], { encoding: "utf8" }),
    )?.[1];
    const setup = await this.send("POST", "/api/setup", {
      token,
      name: "Ada Admin",
      email: "admin@example.com",
      password,
    });
    this.cookie = setup.headers.get("Set-Cookie")?.split(";")[0] ?? "";
    ({ id: this.connectionId } = await this.read<{ id: string }>("POST", "/api/connections", {
      name: "Shop",
      host: `${prefix}-postgres`,
      port: 5432,
      database: "shop",
      username: "reader",
      password: "reader",
      tls_mode: "disable",
      ca_certificate: "",
      max_connections: 8,
      statement_timeout_seconds: 60,
      row_limit: 10_000,
      byte_limit_megabytes: 50,
      time_zone: "UTC",
      default_access: "sql",
      expose_user_identity: false,
    }));
    psql(this.name, seed);
    this.dashboard = await this.read(
      "GET",
      `/api/dashboards/${psql(this.name, "SELECT id FROM plotgres.dashboards WHERE name = 'Board 1'").trim()}`,
    );
  }

  /** Runs a card and returns its last line. */
  async runCard(index: number, cookie = this.cookie): Promise<string> {
    const { id, version, cards: all } = this.dashboard;
    return (
      await this.send("POST", `/api/dashboards/${id}/cards/${all[index]?.id ?? ""}/run`, { version }, cookie)
    ).text();
  }

  /** Opens the dashboard as the browser does, with three cards at a time. Returns how many were refused. */
  async open(cookie: string): Promise<number> {
    await (await this.send("GET", `/api/dashboards/${this.dashboard.id}`, undefined, cookie)).arrayBuffer();
    const left = this.dashboard.cards.map((_, index) => index);
    let refused = 0;
    await Promise.all(
      [1, 2, 3].map(async () => {
        for (let next = left.shift(); next !== undefined; next = left.shift()) {
          refused += (await this.runCard(next, cookie)).includes('"error":{') ? 1 : 0;
        }
      }),
    );
    return refused;
  }
}

const versions = [
  new Version("before", variable("BEFORE", "ghcr.io/sealos/plotgres:latest"), 0),
  new Version("after", variable("AFTER", "plotgres:dev"), 1),
];

const rows: Record<string, Record<string, string | number>> = {};
const note = (what: string, version: Version, value: string | number) => {
  (rows[what] ??= {})[version.name] = typeof value === "number" ? Math.round(value) : value;
  console.log(`${version.name.padEnd(7)} ${what}: ${String(value)}`);
};

/** The median of a figure, and how far its values are apart if they differ. */
const noteSpread = (what: string, version: Version, values: readonly number[]) => {
  const [least, middle, most] = [Math.min(...values), median(values), Math.max(...values)].map(Math.round);
  note(what, version, least === most ? (middle ?? NaN) : `${String(middle)} (${String(least)} to ${String(most)})`);
};

/** From the log of PostgreSQL, which has every query on the shop while the browser is measured. */
const queries = () => {
  const log = execFileSync("sh", ["-c", `docker logs ${prefix}-postgres 2>&1`], {
    encoding: "utf8",
    maxBuffer: 2 ** 28,
  });
  /** The processes of PostgreSQL that run one. What is cancelled while a query is only prepared counts for nothing. */
  const running = new Set<string>();
  const found = { begun: 0, cancelled: 0 };
  for (const [, process = "", text = ""] of log.matchAll(/^\S+ \S+ \S+ \[(\d+)\] (.*)$/gm)) {
    if (/^LOG: {2}(?:execute|statement)/.test(text)) {
      running.delete(process);
      if (text.includes("pg_sleep(")) {
        running.add(process);
        found.begun++;
      }
    } else if (text.includes("canceling statement due to user request") && running.delete(process)) {
      found.cancelled++;
    }
  }
  return found;
};

async function roundTrips(version: Version, act: () => Promise<unknown>): Promise<number> {
  await proxy("/reset", "POST");
  await act();
  await setTimeout(300); // What is written after the answer.
  return (await proxy("/"))[version.counted] ?? 0;
}

async function measurePages(version: Version) {
  const opened = await chromium.launch(browser === "" ? {} : { executablePath: browser });
  const context = await opened.newContext({ viewport: { width: 1280, height: 800 } });
  const [name = "", value = ""] = version.cookie.split("=");
  await context.addCookies([{ name, value, url: version.url }]);
  const page = await context.newPage();
  const session = await context.newCDPSession(page);
  await session.send("Network.enable");
  let [bytes, last] = [0, 0];
  const paths = new Map<string, string>();
  session.on("Network.responseReceived", ({ requestId, response }) => {
    paths.set(requestId, new URL(response.url).pathname);
  });
  session.on("Network.loadingFinished", ({ requestId, encodedDataLength }) => {
    last = performance.now();
    if (paths.get(requestId)?.startsWith("/api/") === true) {
      bytes += encodedDataLength;
    }
  });
  const visit = async (what: string, path: string, go: () => Promise<unknown>) => {
    bytes = 0;
    await go();
    await page.waitForURL((url) => url.pathname === path);
    // Not the event of the browser: it comes only once, and most of these pages open without loading anew.
    last = performance.now();
    await until("The page", () => performance.now() - last > 2000);
    note(`${what}: bytes from the API`, version, bytes);
  };
  await visit("Open the questions", "/questions", () => page.goto(`${version.url}/questions`));
  await page.getByRole("table", { name: "Questions" }).waitFor();
  note(
    "Open the questions: elements of the page",
    version,
    await page.evaluate(() => document.querySelectorAll("*").length),
  );
  await visit("Go on to the settings", "/settings", () => page.getByRole("link", { name: "Settings" }).first().click());
  await page.goto("about:blank");
  await visit("Open a dashboard", `/dashboards/${version.dashboard.id}`, () =>
    page.goto(`${version.url}/dashboards/${version.dashboard.id}`),
  );
  await context.close();
  const fresh = await opened.newContext();
  await fresh.addCookies([{ name, value, url: version.url }]);
  const first = await fresh.newPage();
  let loaded = 0;
  first.on("response", (response) => {
    loaded += new URL(response.url()).pathname.startsWith("/api/") ? 0 : 1;
  });
  await first.goto(`${version.url}/dashboards/${version.dashboard.id}`);
  await first.waitForLoadState("networkidle");
  note("Open a dashboard: files", version, loaded);
  await opened.close();
}

async function measureCards(version: Version) {
  // Each connection to the database learns the statements first.
  for (let round = 0; round < 3; round++) {
    await version.open(version.cookie);
  }
  const single: number[] = [];
  for (let index = 0; index < repeats; index++) {
    single.push(await roundTrips(version, () => version.runCard(index)));
  }
  note("Run a card: round trips", version, median(single));
  note(
    `Open a dashboard with ${String(cards)} cards: round trips`,
    version,
    await roundTrips(version, () => version.open(version.cookie)),
  );
}

/** Everybody opens the same dashboard at the same moment, and each round trip takes 5 ms longer. */
async function measureCrowd() {
  const cookies = new Map<Version, string[]>();
  for (const version of versions) {
    const all: string[] = [];
    for (let person = 1; person <= people; person++) {
      all.push(await version.signIn(`person${String(person)}@example.com`));
    }
    cookies.set(version, all);
  }
  await proxy("/slow", "POST");
  const [seconds, refused] = [new Map<Version, number[]>(), new Map<Version, number[]>()];
  for (let round = 0; round < repeats; round++) {
    for (const version of round % 2 === 0 ? versions : [...versions].reverse()) {
      const started = performance.now();
      const counts = await Promise.all((cookies.get(version) ?? []).map((cookie) => version.open(cookie)));
      seconds.set(version, [...(seconds.get(version) ?? []), (performance.now() - started) / 1000]);
      refused.set(version, [...(refused.get(version) ?? []), counts.reduce((sum, count) => sum + count, 0)]);
    }
  }
  await proxy("/fast", "POST");
  for (const version of versions) {
    note(
      `${String(people)} people open it at once: refused cards of ${String(people * cards)}, median`,
      version,
      median(refused.get(version) ?? []),
    );
    note(
      `${String(people)} people open it at once: seconds, median`,
      version,
      median(seconds.get(version) ?? []).toFixed(1),
    );
  }
}

/** Three people ask for eight slow queries each, and then somebody new asks for one. */
async function measureTurns(version: Version) {
  const [first = "", second = "", third = "", newcomer = ""] = await Promise.all(
    [1, 2, 3, 4].map((person) => version.signIn(`person${String(person)}@example.com`)),
  );
  const run = async (cookie: string, n: number) =>
    (
      await version.send(
        "POST",
        `/api/connections/${version.connectionId}/run`,
        { sql: `SELECT ${String(n)} FROM pg_sleep(1)` },
        cookie,
      )
    ).text();
  let before = 0;
  const others = [first, second, third].flatMap((cookie, person) =>
    Array.from({ length: 8 }, (_, n) =>
      run(cookie, person * 10 + n).then(() => {
        before++;
      }),
    ),
  );
  await until(
    "The queue",
    () =>
      Number(
        psql("shop", "SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND query LIKE '%pg_sleep(1)'"),
      ) >= 8,
  );
  await setTimeout(300);
  const ended = await run(newcomer, 100).then(() => before);
  await Promise.all(others);
  note("Three people wait for 24 queries: how many end before that of somebody new", version, ended);
}

function remove() {
  for (const name of ["before", "after", "proxy", "postgres"]) {
    execFileSync("sh", ["-c", `docker rm --force --volumes ${prefix}-${name} 2>/dev/null || true`]);
  }
  execFileSync("sh", ["-c", `docker network rm ${prefix} 2>/dev/null || true`]);
}

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    remove();
    process.exit(1);
  });
}
remove();
try {
  docker("network", "create", prefix);
  docker(
    "run",
    "--detach",
    "--name",
    `${prefix}-postgres`,
    "--network",
    prefix,
    "--env",
    "POSTGRES_PASSWORD=made-up",
    "postgres:18-alpine",
    "-c",
    "max_connections=300",
  );
  docker(
    "run",
    "--detach",
    "--name",
    `${prefix}-proxy`,
    "--network",
    prefix,
    "--publish",
    `127.0.0.1:${String(port + 2)}:9999`,
    "--volume",
    `${import.meta.dirname}:/measure:ro`,
    "--env",
    `LISTEN=6001:${prefix}-postgres:5432,6002:${prefix}-postgres:5432`,
    "node:24-alpine",
    "node",
    "/measure/proxy.ts",
  );
  await until(
    "PostgreSQL",
    () =>
      psql("postgres", "SELECT 1").trim() === "1" &&
      docker("exec", `${prefix}-postgres`, "pg_isready", "--host", "127.0.0.1", "--username", "postgres") !== "",
  );
  psql("postgres", "CREATE ROLE reader LOGIN PASSWORD 'reader'");
  psql("postgres", "CREATE DATABASE shop");
  for (const version of versions) {
    await version.start();
  }
  console.log(`${String(questions)} questions, ${String(dashboards)} dashboards, ${String(people + 1)} people`);
  for (const version of versions) {
    if (parts.includes("pages")) {
      await measurePages(version);
    }
    if (parts.includes("cards")) {
      await measureCards(version);
    }
    if (parts.includes("turns")) {
      await measureTurns(version);
    }
  }
  if (parts.includes("crowd")) {
    await measureCrowd();
  }
  if (browserParts.some((part) => parts.includes(part))) {
    psql("postgres", "ALTER DATABASE shop SET log_statement = 'all'");
    await measureBrowser({
      versions,
      parts,
      repeats,
      browserPath: browser,
      host: `${prefix}-postgres`,
      queries,
      note: noteSpread,
    });
  }
  console.table(rows);
} finally {
  remove();
}
