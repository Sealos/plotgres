/* What the tests of the installed packages share. scripts/test-node.sh sets the variables. */
import { type ChildProcess, execFile, spawn } from "node:child_process";
import { once } from "node:events";
import { connect as connectSocket, createServer } from "node:net";
import { afterEach } from "node:test";
import { promisify } from "node:util";

const { TEST_DATABASE_URL: databaseUrl = "", TEST_PSQL: psql = '["psql"]' } = process.env;
/** The PostgreSQL of the tests, for Plotgres and for its connections. */
export const postgres = new URL(databaseUrl);

/** How Plotgres has to run in these tests: as the program, which nobody has to ask for, or as WebAssembly. */
export const runsAs = process.env.TEST_RUN_AS === "webassembly" ? "webassembly" : "program";

export const encryptionKey = Buffer.alloc(32, 7).toString("base64");
export const password = "made-up password";

/** Runs SQL as the administrator of PostgreSQL. */
export async function sql(statement: string, database = "postgres"): Promise<string> {
  const [program = "", ...parameters] = JSON.parse(psql) as string[];
  const { stdout } = await promisify(execFile)(program, [
    ...parameters,
    "--no-psqlrc",
    "--quiet",
    "--tuples-only",
    "--no-align",
    "--set=ON_ERROR_STOP=1",
    "--dbname",
    database,
    "--command",
    statement,
  ]);
  return stdout.trim();
}

let databases = 0;
/** A new database for the data of Plotgres, and its address. */
export async function newDatabase(): Promise<{ name: string; url: string }> {
  const name = `plotgres_node_${String(process.pid)}_${String(++databases)}`;
  await sql(`CREATE DATABASE ${name}`);
  const address = new URL(databaseUrl);
  address.pathname = `/${name}`;
  return { name, url: address.href };
}

export async function freePort(): Promise<number> {
  const server = createServer().listen(0, "127.0.0.1");
  await once(server, "listening");
  const { port } = server.address() as { port: number };
  server.close();
  await once(server, "close");
  return port;
}

/** Asks until the answer is something, for at most a minute. */
export async function until<T>(
  what: string,
  ask: () => T | undefined | false | Promise<T | undefined | false>,
): Promise<T> {
  for (const end = Date.now() + 60_000; ;) {
    const answer = await ask();
    if (answer !== undefined && answer !== false) {
      return answer;
    }
    if (Date.now() > end) {
      throw new Error(`waited in vain for ${what}`);
    }
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
}

export interface Application {
  origin: string;
  process: ChildProcess;
  output: () => string;
  /** Ends it like an orchestrator does, and returns its exit code. */
  stop: () => Promise<number | null>;
}

/** Those that this file started and that have not ended yet. */
const running = new Map<ChildProcess, () => string>();
// Nothing that a test left behind may live longer than the tests, also if they were ended because one hangs.
process.on("exit", () => {
  for (const child of running.keys()) {
    child.kill("SIGKILL");
  }
});
// Why a test failed is often only in what the server wrote.
afterEach((context) => {
  if ("passed" in context && !context.passed) {
    for (const [{ pid }, output] of running) {
      console.error(
        `--- "${context.name}" failed. The application ${String(pid)} still runs, and wrote:\n${lastOf(output())}\n---`,
      );
    }
  }
});
/** Without the lines about the tables of a new database, which there are always. */
const lastOf = (output: string) =>
  output
    .split("\n")
    .filter((line) => !line.includes('"migration applied"'))
    .join("\n")
    .slice(-6000);

/**
 * Starts a program that has Plotgres in it, in a process of its own. It listens on PORT and takes the settings from the
 * environment, which also has variables that must have no effect.
 */
export async function startApplication(
  command: readonly string[],
  environment: Record<string, string>,
  {
    cwd = import.meta.dirname,
    path = "",
    port,
    isAnswer = async (address) => (await fetch(`${address + path}/readyz`)).status === 200,
  }: { cwd?: string; path?: string; port?: number; isAnswer?: (origin: string) => Promise<boolean> } = {},
): Promise<Application> {
  const own = port ?? (await freePort());
  const origin = `http://127.0.0.1:${String(own)}`;
  const { PATH, HOME, SystemRoot, TEMP } = process.env;
  const child = spawn(process.execPath, command, {
    cwd,
    stdio: ["ignore", "pipe", "pipe", "ipc"],
    env: {
      PATH,
      HOME,
      SystemRoot,
      TEMP,
      PORT: String(own),
      PLOTGRES_ENCRYPTION_KEY: encryptionKey,
      PLOTGRES_PUBLIC_URL: origin + path,
      // They belong to the application.
      DATABASE_URL: "postgres://nobody:secret-of-the-application@127.0.0.1:1/elsewhere",
      PGHOST: "127.0.0.1",
      PGPORT: "1",
      PGPASSWORD: "secret-of-the-application",
      PGSSLMODE: "verify-full",
      PGSERVICE: "missing",
      SECRET_OF_THE_APPLICATION: "secret-of-the-application",
      ...(runsAs === "webassembly" ? { PLOTGRES_RUN_AS: runsAs } : {}),
      ...environment,
    },
  });
  let output = "";
  for (const stream of [child.stdout, child.stderr]) {
    stream?.setEncoding("utf8").on("data", (text: string) => {
      output += text;
    });
  }
  running.set(child, () => output);
  child.once("exit", () => {
    running.delete(child);
  });
  const isRunning = () => child.exitCode === null && child.signalCode === null;
  const stop = async () => {
    if (isRunning()) {
      child.kill("SIGTERM");
      await once(child, "exit");
    }
    return child.exitCode;
  };
  try {
    await until("Plotgres to be ready", async () => {
      if (!isRunning()) {
        throw new Error("the application ended");
      }
      return isAnswer(origin).catch(() => false);
    });
  } catch (error) {
    await stop();
    throw new Error(`${String(error)}\n${output}`, { cause: error });
  }
  return { origin, process: child, output: () => output, stop };
}

export interface Answer<T> {
  status: number;
  headers: Headers;
  text: string;
  body: T;
}

/** A browser of somebody: it keeps the cookies. */
export class Person {
  readonly base: string;
  readonly headers: Record<string, string>;
  readonly #cookies = new Map<string, string>();

  constructor(base: string, headers: Record<string, string> = {}) {
    this.base = base;
    this.headers = headers;
  }

  get cookie(): string {
    return [...this.#cookies].map(([name, value]) => `${name}=${value}`).join("; ");
  }

  async send(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<Response> {
    const response = await fetch(this.base + path, {
      method,
      redirect: "manual",
      headers: {
        ...this.headers,
        Cookie: this.cookie,
        ...(method === "GET" ? {} : { "Content-Type": "application/json" }),
      },
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      ...(signal ? { signal } : {}),
    });
    for (const cookie of response.headers.getSetCookie()) {
      const [, name = "", value = ""] = /^([^=]+)=([^;]*)/.exec(cookie) ?? [];
      this.#cookies.set(name, value);
    }
    return response;
  }

  async ask<T = Record<string, unknown>>(method: string, path: string, body?: unknown): Promise<Answer<T>> {
    const response = await this.send(method, path, body);
    const text = await response.text();
    const isJSON = response.headers.get("Content-Type")?.startsWith("application/json") ?? false;
    return {
      status: response.status,
      headers: response.headers,
      text,
      body: (isJSON ? JSON.parse(text) : undefined) as T,
    };
  }

  /** `ask` for something that has to work. */
  async get<T = Record<string, unknown>>(method: string, path: string, body?: unknown): Promise<T> {
    const answer = await this.ask<T>(method, path, body);
    if (answer.status >= 300) {
      throw new Error(`${method} ${path} answers ${String(answer.status)}: ${answer.text}`);
    }
    return answer.body;
  }
}

/**
 * Sends a body that is too large and then another request, both on one connection, as a proxy or a browser does. Returns
 * the first line of each answer, and what happened to the connection. Clients in Node hide this, because most take
 * another connection.
 */
export async function afterTooLarge(person: Person, connection: string): Promise<string[]> {
  const { hostname, port, host, pathname } = new URL(person.base);
  const began = performance.now();
  const seen: string[] = [];
  const socket = connectSocket(Number(port), hostname);
  const note = (what: string) => {
    seen.push(`${what} after ${String(Math.round(performance.now() - began))} ms`);
  };
  socket.setEncoding("utf8").on("data", (text: string) => {
    text.match(/HTTP\/1\.1 \d+/g)?.forEach(note);
  });
  socket
    .on("end", () => {
      note("end");
    })
    .on("error", (error: NodeJS.ErrnoException) => {
      note(error.code ?? error.message);
    });
  const closed = new Promise<void>((resolve) => {
    socket.on("close", () => {
      resolve();
    });
  });
  const size = 30_000_000;
  socket.write(
    `POST ${pathname.replace(/\/$/, "")}/api/connections/${connection}/run HTTP/1.1\r\nHost: ${host}\r\nCookie: ${person.cookie}\r\nContent-Type: application/json\r\nContent-Length: ${String(size)}\r\n\r\n`,
  );
  socket.write(new Uint8Array(size).fill(120));
  const answered = (count: number) =>
    until(
      `answer ${String(count)}`,
      () => socket.destroyed || seen.filter((line) => line.startsWith("HTTP")).length >= count,
    );
  try {
    await answered(1);
    socket.write(`GET ${pathname.replace(/\/$/, "")}/healthz HTTP/1.1\r\nHost: ${host}\r\n\r\n`);
    await answered(2);
  } catch {
    note("nothing more"); // The caller shows what came.
  }
  socket.destroy();
  await closed;
  return seen;
}

/** Finds the token in the output, creates the administrator, and signs in. */
export async function setUp(application: Application, path = ""): Promise<Person> {
  const token = await until("the token of the setup", () => /with this token:\s+(\S+)/.exec(application.output())?.[1]);
  const ada = new Person(application.origin + path);
  await ada.get("POST", "/api/setup", { token, name: "Ada", email: "ada@example.com", password });
  await ada.get("POST", "/api/session", { email: "ada@example.com", password });
  return ada;
}

/** Makes a role that can only read. Several files do so at the same time. */
export const makeReader = () =>
  sql(`DO $$ BEGIN
    PERFORM pg_advisory_xact_lock(1);
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'plotgres_reader') THEN CREATE ROLE plotgres_reader LOGIN PASSWORD 'reader'; END IF;
  END $$`);

/** What an administrator enters to connect the database `postgres`. */
export const target = (name: string, more: object = {}) => ({
  name,
  host: postgres.hostname,
  port: Number(postgres.port || 5432),
  database: "postgres",
  username: "plotgres_reader",
  password: "reader",
  tls_mode: "disable",
  ca_certificate: "",
  max_connections: 5,
  statement_timeout_seconds: 60,
  row_limit: 500_000,
  byte_limit_megabytes: 200,
  time_zone: "UTC",
  default_access: "sql",
  expose_user_identity: false,
  ...more,
});

/** Connects it, and returns the identifier of the connection. */
export async function connect(person: Person, name: string, more: object = {}): Promise<string> {
  return (await person.get<{ id: string }>("POST", "/api/connections", target(name, more))).id;
}

/** Runs SQL through Plotgres, and returns the lines of the result: what it is, the rows, and how it ended. */
export async function run(person: Person, connection: string, statement: string): Promise<unknown[]> {
  const { status, text } = await person.ask("POST", `/api/connections/${connection}/run`, { sql: statement });
  if (status !== 200) {
    throw new Error(text);
  }
  return text
    .trimEnd()
    .split("\n")
    .map((line) => JSON.parse(line) as unknown);
}

/** Whether PostgreSQL works on a query with this text now. */
export const isRunning = async (text: string) =>
  (await sql(
    `SELECT count(*) FROM pg_stat_activity WHERE state = 'active' AND usename = 'plotgres_reader' AND query LIKE '%${text}%'`,
  )) !== "0";

/** What the log says about how Plotgres runs. */
export const howItRuns = (application: Application) =>
  until("how it runs", () => logOf(application).find((entry) => entry.runs_as !== undefined)) as Promise<{
    runs_as: string;
    pid?: number;
    reason?: string;
    level: string;
  }>;

/** Whether there is a process with this number. */
export function isAlive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

const unknown = "a program without a known name";

/** The name of the program with this number, as the operating system tells it, or nothing if it has ended. */
async function nameOf(pid: number): Promise<string> {
  const [command, ...parameters] =
    process.platform === "win32"
      ? (["tasklist", "/FO", "CSV", "/NH", "/FI", `PID eq ${String(pid)}`] as const)
      : (["ps", "-o", "command=", "-p", String(pid)] as const);
  return promisify(execFile)(command, parameters).then(
    ({ stdout }) => stdout.trim(),
    () => (isAlive(pid) ? unknown : ""),
  );
}

/**
 * Waits until the program of Plotgres with this number has ended. A number alone is not enough: Windows soon gives that of a
 * program that ended to another one, which then seems to be it.
 */
export async function programEnds(pid: number): Promise<void> {
  let name = "";
  try {
    await until("the program to end", async () => {
      name = isAlive(pid) ? await nameOf(pid) : "";
      return name !== unknown && !/plotgres\.exe|in-node/.test(name);
    });
  } catch (error) {
    throw new Error(`process ${String(pid)} still runs: ${name}`, { cause: error });
  }
}

/** What Plotgres wrote into the log. The application can write there too. */
export const logOf = (application: Application) =>
  application
    .output()
    .split("\n")
    .filter((line) => line.startsWith("{") && line.endsWith("}"))
    .map((line) => JSON.parse(line) as Record<string, unknown>);
