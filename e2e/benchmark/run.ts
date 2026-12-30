// Measures what Plotgres needs, beside its last release or beside Metabase and Redash. See docs/benchmarks.md.
//
// usage: make benchmark [SET=versions|products] [MACHINE=team|small] [ROUNDS=n] [TRIAL=1] [BEFORE=image] [AFTER=image]
//
// TRIAL=1 makes one short round, to try this program. Its numbers mean nothing, like those of a computer that also
// does something else.
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { cpus, totalmem } from "node:os";
import { setTimeout } from "node:timers/promises";
import { createGzip } from "node:zlib";

import type { Usage } from "./groups.ts";
import { Metabase } from "./metabase.ts";
import { median, quantile, type Round } from "./metrics.ts";
import { Plotgres } from "./plotgres.ts";
import { Redash } from "./redash.ts";
import { report, type Results } from "./report.ts";
import {
  docker,
  groups,
  machines,
  otherProcessors,
  prefix,
  prepareMachine,
  psql,
  removeAll,
  startData,
  type Product,
} from "./stack.ts";
import { cards, large, work } from "./work.ts";

const variable = (name: string, fallback: string) => {
  const value = process.env[name];
  return value === undefined || value === "" ? fallback : value;
};
const set = variable("SET", "versions") === "products" ? "products" : "versions";
const machineName = variable("MACHINE", "team");
const machine = machines[machineName];
if (machine === undefined) {
  throw new Error(`MACHINE is one of ${Object.keys(machines).join(", ")}`);
}
const isTrial = variable("TRIAL", "") === "1";
const rounds = Number(variable("ROUNDS", isTrial ? "1" : set === "versions" ? "7" : "3"));
const [before, after] = [variable("BEFORE", "ghcr.io/sealos/plotgres:latest"), variable("AFTER", "plotgres:dev")];
const people = 10;

/** Seconds. A Java program needs longer until it is quiet and quick, and then all products get that time. */
const seconds = isTrial
  ? { settle: 3, idle: 3, warmUp: 3, team: 8, full: 4, after: 2 }
  : set === "versions"
    ? { settle: 20, idle: 20, warmUp: 10, team: 30, full: 15, after: 10 }
    : { settle: 90, idle: 30, warmUp: 30, team: 40, full: 20, after: 10 };
const downloads = isTrial ? 1 : 3;
const orders = isTrial ? 100_000 : 1_000_000;

const products: Product[] =
  set === "versions"
    ? [new Plotgres("before", before, machine), new Plotgres("plotgres", after, machine)]
    : [new Plotgres("plotgres", after, machine), new Metabase(machine), new Redash(machine)];

/** The bytes of all files of an image, and of the same compressed. Counted here, because Docker counts differently with each of its storage drivers. */
async function sizes(image: string): Promise<{ disk: number; download: number }> {
  const container = await docker("create", "--name", `${prefix}-size`, image, "none");
  try {
    let [disk, download] = [0, 0];
    const files = spawn("docker", ["export", container], { stdio: ["ignore", "pipe", "inherit"] });
    const zipped = createGzip({ level: 6 });
    files.stdout.on("data", (data: Buffer) => {
      disk += data.length;
    });
    files.stdout.pipe(zipped);
    for await (const data of zipped as AsyncIterable<Buffer>) {
      download += data.length;
    }
    return { disk: disk / 1e6, download: download / 1e6 };
  } finally {
    await docker("rm", container);
  }
}

/** The sum over the application, or over everything else that a product needs. */
const sum = (product: Product, usage: Record<string, Usage>, isApplication: boolean, value: (usage: Usage) => number) =>
  product.containers
    .filter(({ role }) => (role === "application") === isApplication)
    .reduce((total, { name }) => total + (usage[name] === undefined ? 0 : value(usage[name])), 0);

/** How a product used the machine while something happened. */
async function observe<T>(product: Product, act: () => Promise<T>) {
  await groups("/reset");
  const [first, started] = [await product.usage(), performance.now()];
  const result = await act();
  const [last, elapsed] = [await product.usage(), (performance.now() - started) / 1000];
  const processor = (isApplication: boolean) =>
    sum(product, last, isApplication, (usage) => usage.processor) -
    sum(product, first, isApplication, (usage) => usage.processor);
  const memory = (isApplication: boolean) => sum(product, last, isApplication, (usage) => usage.highestMemory) / 1e6;
  return {
    result,
    last,
    processor: processor(true),
    otherProcessor: processor(false),
    elapsed,
    memory: memory(true),
    otherMemory: memory(false),
  };
}

const asked = () =>
  Number(
    psql("data", "shop", "SELECT coalesce(sum(calls), 0) FROM pg_stat_statements WHERE query LIKE '%FROM orders o%'"),
  );

async function measure(product: Product, round: number, log: Entry["log"]): Promise<Round> {
  const [person = {}] = product.people;
  const values: Round = {};
  await product.startDatabases();
  await setTimeout(2000); // Its first work is not that of the product.
  if (process.platform === "linux") {
    // Otherwise the kernel counts the files of the program for the container that read them first, in an earlier round.
    // On a Mac, in the virtual machine of OrbStack, this changed nothing.
    await groups("/forget");
  }
  const started = performance.now();
  values.start = await product.startApplication();
  await product.ask(person, "SELECT 1 AS one");
  values.firstAnswer = (performance.now() - started) / 1000;

  await setTimeout(seconds.settle * 1000);
  const quiet = await observe(product, () => setTimeout(seconds.idle * 1000));
  values.idleMemory = sum(product, quiet.last, true, ({ memory }) => memory) / 1e6;
  values.idleResident = (await product.resident()) / 1e6;
  values.idleOtherMemory = sum(product, quiet.last, false, ({ memory }) => memory) / 1e6;
  values.idleProcessor = (100 * quiet.processor) / quiet.elapsed;
  values.idleOtherProcessor = (100 * quiet.otherProcessor) / quiet.elapsed;
  log.idle = Object.fromEntries(Object.entries(quiet.last).map(([name, { memory }]) => [name, memory / 1e6]));

  const warmUp = await work(product, seconds.warmUp, true, 100 + round);
  const askedBefore = asked();
  const team = await observe(product, () => work(product, seconds.team, true, round));
  values.workMemory = team.memory;
  values.workOtherMemory = team.otherMemory;
  values.workProcessor = (100 * team.processor) / team.elapsed;
  values.workOtherProcessor = (100 * team.otherProcessor) / team.elapsed;
  values.card = median(team.result.cards);
  values.slowCard = quantile(team.result.cards, 0.95);
  values.dashboard = median(team.result.dashboards);
  values.question = median(team.result.questions);
  values.queries = (asked() - askedBefore) / (team.result.cards.length + team.result.questions.length);

  const full = await observe(product, () => work(product, seconds.full, false, 200 + round));
  const answers = full.result.cards.length + full.result.questions.length;
  values.throughput = answers / full.result.seconds;
  values.throughputMemory = full.memory;
  values.processorPerCard = (1000 * full.processor) / answers;

  try {
    const files = await observe(product, async () => {
      const all = [];
      for (let n = 0; n < downloads; n++) {
        const file = await product.download(person, large(orders / 2));
        if (file.lines !== orders / 2 + 1) {
          throw new Error(`${product.name}: the file has ${String(file.lines)} lines`);
        }
        all.push(file);
      }
      return all;
    });
    values.largeFirst = median(files.result.map(({ firstByte }) => firstByte));
    values.largeSeconds = median(files.result.map((file) => file.seconds));
    values.largeMemory = files.memory;
  } catch (error) {
    // The rest of the round is complete, so it counts.
    log.problems.push(`${product.name}, round ${String(round)}, the large result: ${String(error)}`);
  }

  await setTimeout(seconds.after * 1000);
  values.afterMemory = sum(product, await product.usage(), true, ({ memory }) => memory) / 1e6;
  values.failures = warmUp.failures + team.result.failures + full.result.failures;
  const failure = warmUp.firstFailure ?? team.result.firstFailure ?? full.result.firstFailure;
  if (failure !== undefined) {
    console.log(`  The first of ${String(values.failures)} failures: ${failure}`);
  }
  return values;
}

async function host(): Promise<string> {
  const {
    NCPU: processors,
    ServerVersion: version,
    OperatingSystem: system,
    KernelVersion: kernel,
  } = JSON.parse(await docker("info", "--format", "{{json .}}")) as Record<string, string | number>;
  return `${cpus()[0]?.model.trim() ?? "an unknown processor"} with ${String(processors)} processors and ${(totalmem() / 2 ** 30).toFixed(0)} GB, ${String(system)}, Linux ${String(kernel)}, Docker ${String(version)}`;
}

interface Entry {
  product: Product;
  log: Results["products"][number];
  /** What is measured only once. */
  first: Round;
  isBroken: boolean;
}

const logOf = ({ name, image, containers }: Product): Results["products"][number] => ({
  name,
  image,
  containers: containers.map(({ name: container, role, image: from }) => ({ name: container, role, image: from })),
  rounds: [],
  problems: [],
});

let isEnding = false;
for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    isEnding = true;
    // What is being created right now is there a moment later.
    void removeAll()
      .then(() => setTimeout(1000))
      .then(removeAll)
      .finally(() => process.exit(1));
  });
}
await removeAll();
try {
  if (process.platform === "linux") {
    // The requests must not take time from what is measured.
    execFileSync("taskset", ["--all-tasks", "--cpu-list", "--pid", otherProcessors, String(process.pid)], {
      stdio: "ignore",
    });
  }
  await prepareMachine();
  const entries = products.map((product): Entry => ({ product, log: logOf(product), first: {}, isBroken: false }));
  const results: Results = {
    set,
    machine: machineName,
    description: machine.description,
    host: await host(),
    started: new Date().toISOString(),
    commit: variable("GITHUB_SHA", ""),
    ref: variable("GITHUB_REF_NAME", ""),
    isTrial,
    checksum: await startData(
      readFileSync(new URL("data.sql", import.meta.url), "utf8").replaceAll(":orders", String(orders)),
    ),
    products: entries.map(({ log }) => log),
  };

  /** What one product cannot do is a result, and the others go on. */
  const attempt = async (entry: Entry, what: string, act: () => Promise<void>) => {
    const { product } = entry;
    if (isEnding) {
      return;
    }
    console.log(`${new Date().toISOString().slice(11, 19)} ${product.name}: ${what}`);
    try {
      await act();
    } catch (error) {
      const stopped = await product.stopped().catch(() => []);
      entry.log.problems.push(
        `${product.name}, ${what}: ${[error instanceof Error ? error.message : String(error), ...stopped].join("; ")}`,
      );
      entry.isBroken = true;
      console.log(entry.log.problems.at(-1), `\n${await product.logs().catch(() => "")}`);
    }
    await product.stop().catch(() => undefined);
  };

  for (const entry of entries) {
    await attempt(entry, "install", async () => {
      const { product } = entry;
      const images = (isApplication: boolean) => [
        ...new Set(
          product.containers.filter(({ role }) => (role === "application") === isApplication).map(({ image }) => image),
        ),
      ];
      const add = async (all: string[]) => {
        const each = [];
        for (const image of all) {
          each.push(await sizes(image));
        }
        return {
          disk: each.reduce((total, { disk }) => total + disk, 0),
          download: each.reduce((total, { download }) => total + download, 0),
        };
      };
      const own = await add(images(true));
      const other = await add(images(false));
      const firstStart = (await product.install()) + (await product.startApplication());
      entry.first = { ...own, otherDisk: other.disk, firstStart };
      await product.setUp(people, cards);
      await work(product, 1, false, 0);
    });
  }
  for (let round = 1; round <= rounds; round++) {
    // Whoever comes second finds a warmer or a slower machine, so they change places.
    for (const entry of round % 2 === 1 ? entries : [...entries].reverse()) {
      if (!entry.isBroken) {
        await attempt(entry, `round ${String(round)} of ${String(rounds)}`, async () => {
          const values = await measure(entry.product, round, entry.log);
          const stopped = await entry.product.stopped();
          entry.log.problems.push(
            ...stopped.map((problem) => `${entry.product.name}, round ${String(round)}: ${problem}`),
          );
          // Where nothing was answered, there is no median either.
          entry.log.rounds.push(
            Object.fromEntries(
              Object.entries({ ...entry.first, ...values }).filter(([, value]) => Number.isFinite(value)),
            ),
          );
        });
      }
    }
  }

  const folder = new URL("../test-results/benchmark/", import.meta.url);
  mkdirSync(folder, { recursive: true });
  const { text, problems } = report(results);
  writeFileSync(new URL(`${set}-${machineName}.json`, folder), `${JSON.stringify(results, null, 1)}\n`);
  writeFileSync(new URL(`${set}-${machineName}.md`, folder), text);
  console.log(`\n${text}`);
  process.exitCode = problems.length > 0 ? 1 : 0;
} finally {
  await removeAll();
}
