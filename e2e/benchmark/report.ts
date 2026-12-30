// Makes the summary of a run from its raw results, and says what failed.
//
// usage: node e2e/benchmark/report.ts results.json...
import { readFileSync } from "node:fs";

import {
  judge,
  leastRounds,
  median,
  metrics,
  names,
  type Metric,
  type Name,
  type Round,
  type Verdict,
} from "./metrics.ts";

export interface Results {
  /** Two versions of Plotgres, or Plotgres and other products. */
  set: "versions" | "products";
  machine: string;
  description: string;
  host: string;
  started: string;
  commit: string;
  /** The branch or the tag of the commit. */
  ref: string;
  checksum: string;
  /** Too short to say anything. */
  isTrial: boolean;
  products: {
    name: string;
    image: string;
    containers: { name: string; role: string; image: string }[];
    rounds: Round[];
    /** What went wrong, in words. */
    problems: string[];
    /** The memory of each container when idle, in MB, from the last round. */
    idle?: Record<string, number>;
  }[];
}

/** Which Plotgres this is: a release, or a commit of a branch. */
export const versionOf = ({ ref, commit }: Results) =>
  /^v\d/.test(ref) ? ref : `${ref || "local"} ${commit.slice(0, 7)}`.trim();
/** "metabase/metabase:v0.66.3@sha256:..." is v0.66.3. */
const tagOf = (image: string) => image.split("@")[0]?.split(":").at(-1) ?? "";

/** An error can have a page of HTML in it, and this text gets onto the website. */
export const plain = (text: string) => {
  const line = text.replaceAll(/[^\w.,:;()/%-]+/g, " ").trim();
  return line.length > 200 ? `${line.slice(0, 200)} ...` : line;
};

const words: Record<Verdict, string> = {
  fails: "**much worse**",
  worse: "**worse**",
  better: "better",
  same: "",
  unknown: "",
};

const show = (name: Name, value: number) =>
  Number.isNaN(value)
    ? "–"
    : value.toLocaleString("en", {
        minimumFractionDigits: metrics[name].digits,
        maximumFractionDigits: metrics[name].digits,
      });
const valuesOf = (rounds: readonly Round[], name: Name) => rounds.flatMap((round) => round[name] ?? []);

/** The median, with the lowest and the highest of all rounds. */
function cell(name: Name, rounds: readonly Round[]): string {
  const values = valuesOf(rounds, name);
  const [low, high] = [show(name, Math.min(...values)), show(name, Math.max(...values))];
  return values.length === 0 ? "–" : low === high ? low : `${show(name, median(values))} (${low} – ${high})`;
}

export function report(results: Results): { text: string; problems: string[]; notes: string[] } {
  const { products } = results;
  const [problems, notes]: [string[], string[]] = [[], []];
  const before = products.find(({ name }) => name === "before");
  const own = products.find(({ name }) => name === "plotgres");
  const table = names
    .filter((name) => products.some(({ rounds }) => valuesOf(rounds, name).length > 0))
    .map((name) => {
      const { label, unit, target }: Metric = metrics[name];
      const row = [unit === "" ? label : `${label} (${unit})`, ...products.map(({ rounds }) => cell(name, rounds))];
      if (own !== undefined && target !== undefined && median(valuesOf(own.rounds, name)) >= target) {
        problems.push(
          `${label}: ${show(name, median(valuesOf(own.rounds, name)))} ${unit}, and the target is below ${String(target)} ${unit}`,
        );
      }
      if (before !== undefined && own !== undefined) {
        const pairs = before.rounds.flatMap((round, index) => {
          const [first, second] = [round[name], own.rounds[index]?.[name]];
          return first === undefined || second === undefined ? [] : [{ before: first, after: second }];
        });
        const { change, verdict } = judge(name, pairs);
        row.push(
          Number.isFinite(change) ? `${change > 0 ? "+" : ""}${(change * 100).toFixed(0)}%` : "",
          words[verdict],
        );
        if (verdict === "fails" || verdict === "worse") {
          (verdict === "fails" ? problems : notes).push(
            `${label}: ${show(name, median(pairs.map((pair) => pair.before)))} before, ${show(name, median(pairs.map((pair) => pair.after)))} ${unit} now`,
          );
        }
      }
      return row;
    });
  for (const { name, rounds, problems: found } of products) {
    const failures = valuesOf(rounds, "failures").reduce((sum, count) => sum + count, 0);
    const all = [
      ...found,
      ...(rounds.length === 0 ? [`${name} has no complete round`] : []),
      ...(failures > 0 ? [`${name}: ${String(failures)} requests failed`] : []),
    ];
    // That another product needs more than 1 GB is a result. Elsewhere it means that this program no longer fits to it.
    (results.machine === "small" && name !== "plotgres" && name !== "before" ? notes : problems).push(...all);
  }
  const line = (cells: readonly string[]) => `| ${cells.join(" | ")} |`;
  const head = [
    "",
    ...products.map(({ name, image }) =>
      name === "before"
        ? `last release, ${tagOf(image)}`
        : name === "plotgres"
          ? `Plotgres ${versionOf(results)}`
          : `${name === "metabase" ? "Metabase" : "Redash"} ${tagOf(image)}`,
    ),
    ...(before === undefined ? [] : ["Change", ""]),
  ];
  const list = (title: string, entries: readonly string[]) =>
    entries.length === 0 ? [] : [`**${title}**`, "", ...entries.map((entry) => `- ${plain(entry)}`), ""];
  const text = [
    `### ${results.set === "versions" ? "This version and the last release" : "Plotgres, Metabase and Redash"}, ${results.machine === "small" ? "small server" : "server for a team"}`,
    "",
    ...(results.isTrial ? ["This was a short trial of the program. Its numbers mean nothing.", ""] : []),
    ...list("Failed", problems),
    ...list(results.set === "versions" ? "Worse by more than the noise" : "To know", notes),
    ...(problems.length + notes.length === 0
      ? [results.set === "versions" ? "Nothing is worse by more than the noise." : "All rounds are complete.", ""]
      : []),
    line(head),
    line(head.map((_, index) => (index === 0 ? "---" : "---:"))),
    ...table.map(line),
    "",
    `Median of ${String(Math.max(...products.map(({ rounds }) => rounds.length)))} rounds, with the lowest and the highest. MB are 1,000,000 bytes. ${results.description}, on ${results.host}. Started ${results.started}, checksum of the data ${results.checksum}.`,
    ...(before !== undefined && before.rounds.length < leastRounds
      ? ["", `Fewer than ${String(leastRounds)} rounds, so only the sizes are judged.`]
      : []),
    "",
    "<details><summary>Containers, and their memory when idle</summary>",
    "",
    line(["Product", "Container", "Kind", "Image", "MB"]),
    line(["---", "---", "---", "---", "---:"]),
    ...products.flatMap(({ name, containers, idle }) =>
      containers.map((container) =>
        line([
          name,
          container.name,
          container.role,
          `\`${container.image}\``,
          idle?.[container.name]?.toFixed(1) ?? "–",
        ]),
      ),
    ),
    "",
    "</details>",
    "",
  ].join("\n");
  return { text, problems, notes };
}

if (import.meta.main) {
  let failed = false;
  for (const file of process.argv.slice(2)) {
    const { text, problems } = report(JSON.parse(readFileSync(file, "utf8")) as Results);
    console.log(text);
    failed ||= problems.length > 0;
  }
  process.exitCode = failed ? 1 : 0;
}
