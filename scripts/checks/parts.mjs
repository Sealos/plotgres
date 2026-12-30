// Shares the tests of a group out among several machines, so that each takes about as long. All parts together have every
// test exactly once, because each part makes the same shares from the same list, and takes one of them.
//
// usage: node scripts/checks/parts.mjs GROUP PART PARTS <LIST    One name in each line. Prints those of the part.
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

/** What a test counts that has no time yet, or takes less than this. In seconds, as in times.json. */
export const least = 0.5;

/** The names in this many shares. The longest goes first, always to the share that has least so far. */
export function share(names, times, count) {
  const shares = Array.from({ length: count }, () => ({ seconds: 0, names: [] }));
  const known = [...new Set(names)].map((name) => ({ name, seconds: Math.max(times[name] ?? 0, least) }));
  // By name where the times are the same, so that the order of the list changes nothing.
  known.sort((a, b) => b.seconds - a.seconds || (a.name < b.name ? -1 : 1));
  for (const { name, seconds } of known) {
    const smallest = shares.reduce((a, b) => (b.seconds < a.seconds ? b : a));
    smallest.names.push(name);
    smallest.seconds += seconds;
  }
  return shares;
}

export const readTimes = (file = new URL("times.json", import.meta.url)) => JSON.parse(readFileSync(file, "utf8"));

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const [group, part, parts] = process.argv.slice(2);
  const times = readTimes()[group];
  const [index, count] = [Number(part), Number(parts)];
  if (!times || !Number.isInteger(index) || !Number.isInteger(count) || index < 1 || index > count) {
    console.error(`There is no part ${part} of ${parts} of ${group}.`);
    process.exit(1);
  }
  const names = readFileSync(0, "utf8").split("\n").filter(Boolean);
  const mine = share(names, times, count)[index - 1];
  if (mine.names.length === 0) {
    console.error(`Part ${part} of ${parts} of ${group} has no tests.`);
    process.exit(1);
  }
  console.error(
    `Part ${part} of ${parts}: ${mine.names.length} of ${names.length}, about ${Math.round(mine.seconds)} seconds.`,
  );
  console.log(mine.names.sort().join("\n"));
}
