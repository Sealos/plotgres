import { execFile, execFileSync } from "node:child_process";
import { setTimeout } from "node:timers/promises";
import { promisify } from "node:util";

import type { Usage } from "./groups.ts";
import { images } from "./images.ts";

export const prefix = `${process.env.DOCKER_PREFIX ?? "plotgres-dev"}-benchmark`;
const firstPort = Number(process.env.BENCHMARK_PORT ?? "8095");
const groupsUrl = `http://127.0.0.1:${String(firstPort)}`;
export const productUrl = `http://localhost:${String(firstPort + 1)}`;
export const password = "made-up password 1";

const run = promisify(execFile);
export const docker = async (...args: string[]) => (await run("docker", args, { maxBuffer: 64 << 20 })).stdout.trim();
export const psql = (container: string, database: string, sql: string) =>
  execFileSync(
    "docker",
    ["exec", "-i", `${prefix}-${container}`, "psql", "-qAt", "-v", "ON_ERROR_STOP=1", "-U", "postgres", "-d", database],
    { encoding: "utf8", input: sql, maxBuffer: 64 << 20 },
  ).trim();

/** Nothing that waits can still succeed. */
class Ended extends Error {}

export async function until(what: string, done: () => boolean | Promise<boolean>, seconds = 300) {
  for (const deadline = performance.now() + seconds * 1000; performance.now() < deadline;) {
    try {
      if (await done()) {
        return;
      }
    } catch (error) {
      if (error instanceof Ended) {
        throw error;
      }
    }
    await setTimeout(20);
  }
  throw new Error(`${what} is not ready after ${String(seconds)} seconds`);
}

/** A new PostgreSQL listens only on its socket while it creates the database, so this asks over the network. */
const accepts = (container: string) =>
  until(
    container,
    async () => (await docker("exec", `${prefix}-${container}`, "pg_isready", "--host", "127.0.0.1")) !== "",
  );

/** What a product may use. */
export interface Machine {
  description: string;
  /** Processors of the application. */
  processors: string;
  /** Processors of its database and its queue. */
  databaseProcessors: string;
  /** Memory of all containers of the product together. */
  gigabytes: number;
  isSmall: boolean;
}

export const machines: Record<string, Machine> = {
  team: {
    description: "2 processors for the application, 5 GB for all its containers",
    processors: "0,1",
    databaseProcessors: "2,3",
    gigabytes: 5,
    isSmall: false,
  },
  small: {
    description: "1 processor and 1 GB for all containers together",
    processors: "0",
    databaseProcessors: "0",
    gigabytes: 1,
    isSmall: true,
  },
};
/** The database with the data of the customer, and what makes the requests. */
export const otherProcessors = "2,3";

export interface Container {
  name: string;
  role: "application" | "database" | "queue";
  image: string;
  environment?: Record<string, string>;
  options?: string[];
  command?: string[];
}

const metadata = (database: string): Container => ({
  name: "database",
  role: "database",
  image: images.postgres,
  environment: { POSTGRES_PASSWORD: "made-up", POSTGRES_DB: database },
});

/** Somebody who is signed in. */
export type Person = Record<string, string>;

export interface Download {
  firstByte: number;
  seconds: number;
  lines: number;
}

/** One product with every container that it needs. Only one runs at a time. */
export abstract class Product {
  readonly name: string;
  readonly image: string;
  readonly containers: Container[];
  readonly machine: Machine;
  people: Person[] = [];
  private readonly ids = new Map<string, string>();

  constructor(name: string, image: string, machine: Machine, containers: Container[]) {
    [this.name, this.image, this.machine] = [name, image, machine];
    this.containers = [metadata("app"), ...containers];
  }

  /** The address of the database, for the containers of this product. */
  static databaseHost(name: string) {
    return `${prefix}-${name}-database`;
  }

  /** How many cards of a dashboard its web app loads at once. */
  abstract readonly cardsAtOnce: number;
  /** Whether it says that it can be used. */
  abstract isReady(): Promise<boolean>;
  /** Creates the accounts, the connection, the questions and the dashboard. */
  abstract setUp(people: number, cards: readonly { name: string; sql: string }[]): Promise<void>;
  /** Loads the dashboard itself and returns a function for each card, which loads its result. */
  abstract openDashboard(person: Person): Promise<(() => Promise<void>)[]>;
  /** Runs SQL as the editor does, and reads the result. */
  abstract ask(person: Person, sql: string): Promise<void>;
  /** Downloads the result of SQL as CSV. */
  abstract download(person: Person, sql: string): Promise<Download>;
  /** What has to run once before the first start. */
  prepare(): Promise<void> {
    return Promise.resolve();
  }

  protected containerName(container: Container) {
    return `${prefix}-${this.name}-${container.name}`;
  }

  /** The arguments of "docker create" and "docker run", up to the command. */
  protected arguments(container: Container): string[] {
    const { machine } = this;
    return [
      "--network",
      prefix,
      "--cgroup-parent",
      group.parent,
      "--cpuset-cpus",
      container.role === "application" ? machine.processors : machine.databaseProcessors,
      ...Object.entries(container.environment ?? {}).flatMap(([name, value]) => ["--env", `${name}=${value}`]),
      ...(container.options ?? []),
      container.image,
    ];
  }

  /** Creates the containers and starts the database. Returns the seconds that the preparation before the first start took. */
  async install(): Promise<number> {
    for (const container of this.containers) {
      this.ids.set(
        container.name,
        await docker(
          "create",
          "--name",
          this.containerName(container),
          ...this.arguments(container),
          ...(container.command ?? []),
        ),
      );
    }
    await this.startDatabases();
    const started = performance.now();
    await this.prepare();
    return (performance.now() - started) / 1000;
  }

  async startDatabases() {
    const databases = this.containers.filter(({ role }) => role !== "application");
    for (const container of databases) {
      await docker("start", this.containerName(container));
    }
    // The group is there as long as something runs in it, so it needs its limit each time.
    await groups(`/limit?name=${group.path}&bytes=${String(this.machine.gigabytes * 2 ** 30)}`);
    await accepts(`${this.name}-database`);
  }

  /** Starts the application and returns the seconds until it says that it is ready. */
  async startApplication(): Promise<number> {
    const started = performance.now();
    const names = this.containers
      .filter(({ role }) => role === "application")
      .map((container) => this.containerName(container));
    await docker("start", ...names);
    let looked = started;
    await until(this.name, async () => {
      if (performance.now() - looked > 2000) {
        looked = performance.now();
        if ((await docker("inspect", "--format", "{{.State.Running}}", ...names)).includes("false")) {
          throw new Ended("It stopped while it started");
        }
      }
      return this.isReady();
    });
    const seconds = (performance.now() - started) / 1000;
    await groups(`/watch?ids=${[...this.ids.values()].join(",")}`);
    return seconds;
  }

  async stop() {
    // The database last, because the others still write to it.
    for (const container of [...this.containers].reverse()) {
      await docker("stop", "--timeout", "20", this.containerName(container));
    }
  }

  async usage(): Promise<Record<string, Usage>> {
    const all = await groups("/");
    return Object.fromEntries(
      this.containers.flatMap(({ name }) => {
        const usage = all[this.ids.get(name) ?? ""];
        return usage === undefined ? [] : [[name, usage]];
      }),
    );
  }

  /** Bytes that the processes of the application have in use, also of files. */
  async resident(): Promise<number> {
    const all = (await groups("/resident")) as unknown as Record<string, number>;
    return this.containers
      .filter(({ role }) => role === "application")
      .reduce((sum, { name }) => sum + (all[this.ids.get(name) ?? ""] ?? 0), 0);
  }

  /** What stopped although nobody stopped it, with the reason if the kernel tells it. */
  async stopped(): Promise<string[]> {
    const states = await Promise.all(
      this.containers.map(
        async (container) =>
          `${container.name} ${await docker("inspect", "--format", "{{.State.Status}}, code {{.State.ExitCode}}{{if .State.OOMKilled}}, out of memory{{end}}", this.containerName(container))}`,
      ),
    );
    const killed = Object.entries(await this.usage())
      .filter(([, { killed: count }]) => count > 0)
      .map(([name, { killed: count }]) => `${name}: ${String(count)} processes ended for want of memory`);
    return [...states.filter((state) => !state.includes(" running")), ...killed];
  }

  async logs(lines = 15): Promise<string> {
    const parts = await Promise.all(
      this.containers.map(async (container) => {
        const { stdout, stderr } = await run(
          "docker",
          ["logs", "--tail", String(lines), this.containerName(container)],
          { maxBuffer: 64 << 20 },
        );
        return `--- ${container.name}\n${stdout}${stderr}`;
      }),
    );
    return parts.join("\n");
  }

  protected async send(person: Person, method: string, path: string, body?: object): Promise<Response> {
    const response = await fetch(productUrl + path, {
      method,
      headers: { ...(body === undefined ? {} : { "Content-Type": "application/json" }), ...person },
      redirect: "manual",
      signal: AbortSignal.timeout(120_000),
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    if (response.status >= 400) {
      throw new Error(
        `${this.name}: ${method} ${path}: ${String(response.status)} ${(await response.text()).slice(0, 500)}`,
      );
    }
    return response;
  }

  protected async read<T>(person: Person, method: string, path: string, body?: object): Promise<T> {
    return (await (await this.send(person, method, path, body)).json()) as T;
  }
}

export function cookieOf(response: Response): string {
  return response.headers
    .getSetCookie()
    .map((cookie) => cookie.split(";")[0] ?? "")
    .join("; ");
}

/** Reads an answer to its end, without keeping it. */
export async function receive(response: Response, started: number): Promise<Download> {
  let [firstByte, lines] = [0, 0];
  for await (const chunk of response.body as unknown as AsyncIterable<Uint8Array>) {
    firstByte ||= (performance.now() - started) / 1000;
    for (let at = chunk.indexOf(10); at !== -1; at = chunk.indexOf(10, at + 1)) {
      lines++;
    }
  }
  return { firstByte, seconds: (performance.now() - started) / 1000, lines };
}

/** The control group around the containers of a product, for the memory that they share. */
const group = { parent: "", path: "" };

export async function groups(path: string): Promise<Record<string, Usage>> {
  const response = await fetch(groupsUrl + path, { method: "POST" });
  if (!response.ok) {
    throw new Error(`groups.ts: ${await response.text()}`);
  }
  return (await response.json()) as Record<string, Usage>;
}

export async function prepareMachine() {
  const [driver, version] = (await docker("info", "--format", "{{.CgroupDriver}} {{.CgroupVersion}}")).split(" ");
  if (version !== "2") {
    throw new Error("This needs control groups of version 2");
  }
  // systemd reads a hyphen as a level, and takes only names that end like this.
  const name = prefix.replaceAll(/[-_]/g, "");
  Object.assign(
    group,
    driver === "systemd" ? { parent: `${name}.slice`, path: `${name}.slice` } : { parent: `/${name}`, path: name },
  );
  await docker("network", "create", prefix);
  await docker(
    "run",
    "--detach",
    "--name",
    `${prefix}-groups`,
    "--privileged",
    "--cgroupns",
    "host",
    "--pid",
    "host",
    "--cpuset-cpus",
    otherProcessors,
    "--publish",
    `127.0.0.1:${String(firstPort)}:9999`,
    "--volume",
    "/sys/fs/cgroup:/groups",
    "--volume",
    `${import.meta.dirname}:/benchmark:ro`,
    images.node,
    "node",
    "/benchmark/groups.ts",
  );
  await until("groups.ts", async () => (await fetch(groupsUrl)).ok);
}

/** The database with the data of the customer. It is quick on purpose: the products are measured, not PostgreSQL. */
export async function startData(sql: string): Promise<string> {
  await docker(
    "run",
    "--detach",
    "--name",
    `${prefix}-data`,
    "--network",
    prefix,
    "--cpuset-cpus",
    otherProcessors,
    "--shm-size",
    "256m",
    "--env",
    "POSTGRES_PASSWORD=made-up",
    "--env",
    "POSTGRES_DB=shop",
    images.data,
    "-c",
    "shared_buffers=512MB",
    "-c",
    "jit=off",
    "-c",
    "max_parallel_workers_per_gather=0",
    "-c",
    "shared_preload_libraries=pg_stat_statements",
    "-c",
    "autovacuum=off",
  );
  await accepts("data");
  psql("data", "shop", sql);
  return psql("data", "shop", "SELECT sum(hashtextextended(o::text, 0) % 1000000000) FROM orders o");
}

export async function removeAll() {
  const names = (await docker("ps", "--all", "--filter", `name=^${prefix}-`, "--format", "{{.Names}}"))
    .split("\n")
    .filter(Boolean);
  if (names.length > 0) {
    await docker("rm", "--force", "--volumes", ...names);
  }
  await docker("network", "rm", prefix).catch(() => undefined);
}
