// Adds the results of one run to those before it, and writes the page that shows them all. It changes nothing unless
// the run is complete and has no problem. scripts/publish-benchmark.sh pushes what it writes.
//
// usage: node e2e/benchmark/publish.ts NEW ALL
//
// NEW is a folder with the results of each part of the run, and ALL is the folder benchmark, with the results of all runs.
import { existsSync, globSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { basename, join } from "node:path";

import { median, metrics, names, type Name } from "./metrics.ts";
import { plain, report, versionOf, type Results } from "./report.ts";

const parts = ["versions-team", "versions-small", "products-team", "products-small"] as const;
type Part = (typeof parts)[number];

const read = (file: string) => JSON.parse(readFileSync(file, "utf8")) as Results;

/** The columns of the table with all runs. */
const history: Partial<Record<Name, string>> = {
  disk: "Image, on the disk",
  start: "Start",
  idleResident: "Idle, in use by processes",
  workMemory: "Team, highest",
  throughputMemory: "Without pauses, highest",
  card: "Team, a card",
  throughput: "Without pauses",
};

/** What is kept of a run. A problem can have the answer of another product in it. */
const cleaned = (results: Results): Results => ({
  ...results,
  products: results.products.map((product) => ({ ...product, problems: product.problems.map(plain) })),
});

/** Every text in it, also the names of the fields. */
const textsIn = (value: unknown): string[] =>
  typeof value === "string"
    ? [value]
    : typeof value === "object" && value !== null
      ? Object.entries(value).flatMap(([name, content]) => [name, ...textsIn(content)])
      : [];

/** Why these results must not be published, or nothing. */
export function objection(file: string, results: Results): string | undefined {
  if (basename(file) !== `${results.set}-${results.machine}.json` || !parts.includes(basename(file, ".json") as Part)) {
    return "is not a part of a run";
  }
  if (results.isTrial) {
    return "is a trial";
  }
  // They become a part of the repository and the website without a review, so there is nothing in them but simple texts and numbers.
  if (!textsIn(results).every((text) => /^[\w .,:;@/()+%®™-]*$/.test(text))) {
    return "has a text with unusual characters";
  }
  const values = results.products.flatMap(({ rounds, idle }) => [
    ...rounds.flatMap((round) => Object.entries(round)),
    ...Object.entries(idle ?? {}).map(([, value]) => ["idleMemory", value] as const),
  ]);
  if (
    !values.every(
      ([name, value]) => names.includes(name as Name) && typeof value === "number" && Number.isFinite(value),
    )
  ) {
    return "has a value that is no number";
  }
  const { problems } = report(results);
  return problems.length > 0 ? `has problems: ${problems.join("; ")}` : undefined;
}

/** The page with the newest results of each part, and a table with all runs. */
export function page(runs: readonly { folder: string; parts: Partial<Record<Part, Results>> }[]): string {
  const sorted = [...runs].sort((a, b) => b.folder.localeCompare(a.folder));
  const newest = parts.flatMap((part) => {
    const run = sorted.find((candidate) => candidate.parts[part] !== undefined);
    const results = run?.parts[part];
    return results === undefined ? [] : [report(results).text];
  });
  const columns = Object.entries(history) as [Name, string][];
  const line = (cells: readonly string[]) => `| ${cells.join(" | ")} |`;
  const table = (machine: "team" | "small") =>
    sorted.flatMap(({ folder, parts: { [`versions-${machine}` as const]: results } }) => {
      const rounds = results?.products.find(({ name }) => name === "plotgres")?.rounds;
      return results === undefined || rounds === undefined
        ? []
        : [
            line([
              `[${results.started.slice(0, 10)}](https://github.com/Sealos/plotgres/tree/master/benchmark/runs/${folder})`,
              versionOf(results),
              results.host.split(" with ")[0] ?? "",
              ...columns.map(([name]) =>
                median(rounds.flatMap((round) => round[name] ?? [])).toFixed(metrics[name].digits),
              ),
            ]),
          ];
    });
  const head = ["Date", "Plotgres", "Processor", ...columns.map(([name, label]) => `${label} (${metrics[name].unit})`)];
  return [
    ...newest,
    "### All runs",
    "",
    "Each line is the median of one run. The machines differ from run to run, so sizes and memory can be compared from line to line, and times cannot.",
    "",
    ...(["team", "small"] as const).flatMap((machine) => [
      `**${machine === "team" ? "Server for a team" : "Small server"}**`,
      "",
      line(head),
      line(head.map((_, index) => (index < 3 ? "---" : "---:"))),
      ...table(machine),
      "",
    ]),
  ].join("\n");
}

export function publish(from: string, to: string) {
  const files = globSync("**/*.json", { cwd: from })
    .map((file) => join(from, file))
    .sort();
  const found = files.map((file) => basename(file, ".json"));
  if (!parts.slice(0, 2).every((part) => found.includes(part)) || (found.length !== 2 && found.length !== 4)) {
    throw new Error(`The run is incomplete: it has ${found.join(", ") || "nothing"}`);
  }
  for (const file of files) {
    const reason = objection(file, cleaned(read(file)));
    if (reason !== undefined) {
      throw new Error(`${basename(file)} ${reason}`);
    }
  }
  const { started, commit } = read(files[0] ?? "");
  const folder = `${started.slice(0, 16).replaceAll(":", "")}-${commit.slice(0, 7)}`;
  mkdirSync(join(to, "runs", folder), { recursive: true });
  for (const file of files) {
    const [target, text] = [
      join(to, "runs", folder, basename(file)),
      `${JSON.stringify(cleaned(read(file)), null, 1)}\n`,
    ];
    // Two runs of a commit can start in the same minute.
    if (existsSync(target) && JSON.stringify(cleaned(read(target)), null, 1) !== text.trimEnd()) {
      throw new Error(`${folder} has another run already`);
    }
    writeFileSync(target, text);
  }
  const runs = globSync("*", { cwd: join(to, "runs") }).map((name) => ({
    folder: name,
    parts: Object.fromEntries(
      parts
        .map((part) => [part, join(to, "runs", name, `${part}.json`)] as const)
        .filter(([, file]) => existsSync(file))
        .map(([part, file]) => [part, read(file)]),
    ),
  }));
  // scripts/show-benchmark.sh puts what follows the mark into the website.
  writeFileSync(
    join(to, "README.md"),
    `# Results of the benchmarks\n\nA workflow writes this folder. [Benchmarks](../docs/benchmarks.md) says how to read the numbers and what they cannot tell. The values of each round are in [runs](runs).\n\n<!-- results -->\n${page(runs)}`,
  );
}

if (import.meta.main) {
  const [from = "", to = ""] = process.argv.slice(2);
  publish(from, to);
}
