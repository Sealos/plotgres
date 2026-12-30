// Brings times.json up to date with what the tests took in the last runs, if the parts would otherwise become uneven.
// The workflow "Times of the checks" runs it.
//
// usage: node scripts/checks/times.mjs FOLDER    With one folder for each run, which has its files called times.json.
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

import { least, readTimes, share } from "./parts.mjs";
import { browserMatrix, goMatrix } from "./plan.mjs";

/** How much longer than the average the longest part can be before new times are worth a commit. */
export const tolerance = 1.15;

/** One list of times from those of several runs. Machines differ, so it takes the median. What no run had any more is gone. */
export function combine(runs) {
  const all = {};
  for (const run of runs) {
    for (const [group, times] of Object.entries(run)) {
      for (const [name, seconds] of Object.entries(times)) {
        if (!Number.isFinite(seconds)) throw new Error(`The time of ${name} is no number.`);
        ((all[group] ??= {})[name] ??= []).push(seconds);
      }
    }
  }
  return Object.fromEntries(
    Object.entries(all).map(([group, times]) => [
      group,
      Object.fromEntries(
        Object.entries(times).map(([name, values]) => [
          name,
          values.sort((a, b) => a - b)[Math.floor(values.length / 2)],
        ]),
      ),
    ]),
  );
}

/** How much longer than the average the longest part takes, if old times make the parts and new ones are true. */
export function unevenness(old, now, count) {
  const parts = share(Object.keys(now), old, count).map(({ names }) =>
    names.reduce((sum, name) => sum + Math.max(now[name], least), 0),
  );
  return Math.max(...parts) / (parts.reduce((sum, part) => sum + part, 0) / count);
}

/** The groups for which new times make the longest part noticeably shorter. */
export function outdated(old, now, counts) {
  return Object.keys(counts).filter((group) => {
    const present = unevenness(old[group] ?? {}, now[group], counts[group]);
    // One long test can make a part uneven whatever the times say.
    return present > tolerance && unevenness(now[group], now[group], counts[group]) < present * 0.95;
  });
}

/** The text of times.json. What is short does not need to be there, because everything unknown counts as short. */
export function format(times) {
  const tidy = (group) =>
    Object.fromEntries(
      Object.entries(group)
        .filter(([, seconds]) => seconds >= least)
        .sort(([a], [b]) => (a < b ? -1 : 1))
        .map(([name, seconds]) => [name, Math.round(seconds * 10) / 10]),
    );
  return `${JSON.stringify({ api: tidy(times.api), packages: tidy(times.packages), browser: tidy(times.browser) }, null, 2)}\n`;
}

export const counts = {
  api: goMatrix(["api"])[0].parts,
  packages: goMatrix(["packages"])[0].parts,
  browser: browserMatrix[0].parts,
};

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [folder] = process.argv.slice(2);
  const files = readdirSync(folder, { recursive: true, encoding: "utf8" }).filter((name) =>
    name.endsWith("times.json"),
  );
  const now = combine(files.map((name) => JSON.parse(readFileSync(join(folder, name), "utf8"))));
  const missing = Object.keys(counts).filter((group) => !now[group]);
  if (missing.length > 0) throw new Error(`No run has times for ${missing.join(", ")}.`);
  const old = readTimes();
  const changed = outdated(old, now, counts);
  for (const group of Object.keys(counts)) {
    console.log(
      `${group}: the longest of ${counts[group]} parts takes ${Math.round((unevenness(old[group], now[group], counts[group]) - 1) * 100)}% more than the average`,
    );
  }
  if (changed.length > 0) {
    writeFileSync(new URL("times.json", import.meta.url), format(now));
    console.log(`New times, because of: ${changed.join(", ")}`);
  }
}
