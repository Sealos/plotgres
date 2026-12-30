// What is measured, and when a difference between two versions counts. docs/adr/0042-benchmarks.md has the reasons.

export interface Metric {
  label: string;
  unit: string;
  digits: number;
  /** More is better, as for the throughput. */
  isMoreBetter?: true;
  /** Compared with the last release, this much worse is said in the summary. A part of the value, such as 0.1. */
  worse?: number;
  /** This much worse also ends the run as failed. Only what is steady has it. */
  fails?: number;
  /** A difference below this never counts, in the unit. */
  least?: number;
  /** Plotgres has to stay below this. Issue 1 set it for the idle application and for a team, and we hold the rest to it too. */
  target?: number;
}

export const metrics = {
  download: { label: "Images, compressed", unit: "MB", digits: 1, worse: 0.05, fails: 0.25, least: 0.5 },
  disk: { label: "Images, on the disk", unit: "MB", digits: 1, worse: 0.05, fails: 0.25, least: 1 },
  otherDisk: { label: "Images of the database and the queue, on the disk", unit: "MB", digits: 1 },
  firstStart: { label: "First start, with an empty database", unit: "s", digits: 2 },
  start: { label: "Start, until it says that it is ready", unit: "s", digits: 2, worse: 0.25, least: 0.1 },
  firstAnswer: { label: "Start, until the first query is answered", unit: "s", digits: 2, worse: 0.25, least: 0.1 },
  idleMemory: {
    label: "Idle: memory of the application",
    unit: "MB",
    digits: 1,
    worse: 0.05,
    fails: 0.25,
    least: 1.5,
    target: 100,
  },
  idleResident: {
    label: "Idle: memory in use by the processes of the application, with their files",
    unit: "MB",
    digits: 1,
    worse: 0.05,
    fails: 0.25,
    least: 1.5,
    target: 100,
  },
  idleOtherMemory: { label: "Idle: memory of the database and the queue", unit: "MB", digits: 1, worse: 0.1, least: 5 },
  idleProcessor: { label: "Idle: processor, application", unit: "% of one", digits: 2, worse: 0.5, least: 0.2 },
  idleOtherProcessor: {
    label: "Idle: processor, database and queue",
    unit: "% of one",
    digits: 2,
    worse: 0.5,
    least: 0.2,
  },
  workMemory: {
    label: "Team: highest memory of the application",
    unit: "MB",
    digits: 1,
    worse: 0.15,
    least: 5,
    target: 256,
  },
  workOtherMemory: {
    label: "Team: highest memory of the database and the queue",
    unit: "MB",
    digits: 1,
    worse: 0.1,
    least: 5,
  },
  workProcessor: { label: "Team: processor, application", unit: "% of one", digits: 1, worse: 0.15, least: 1 },
  workOtherProcessor: {
    label: "Team: processor, database and queue",
    unit: "% of one",
    digits: 1,
    worse: 0.15,
    least: 1,
  },
  card: { label: "Team: a card, median", unit: "ms", digits: 0, worse: 0.25, least: 3 },
  slowCard: { label: "Team: a card, 95 of 100 are quicker", unit: "ms", digits: 0, worse: 0.35, least: 10 },
  dashboard: { label: "Team: the whole dashboard, median", unit: "ms", digits: 0, worse: 0.25, least: 10 },
  question: { label: "Team: a query in the editor, median", unit: "ms", digits: 0, worse: 0.25, least: 3 },
  queries: {
    label: "Team: queries on the database with the data, for each that was asked",
    unit: "",
    digits: 2,
    worse: 0.05,
    least: 0.05,
  },
  throughput: {
    label: "Without pauses: cards and queries",
    unit: "per second",
    digits: 1,
    isMoreBetter: true,
    worse: 0.2,
  },
  throughputMemory: {
    label: "Without pauses: highest memory of the application",
    unit: "MB",
    digits: 1,
    worse: 0.15,
    least: 5,
    target: 256,
  },
  processorPerCard: {
    label: "Without pauses: processor time of the application for each",
    unit: "ms",
    digits: 2,
    worse: 0.1,
    least: 0.2,
  },
  largeFirst: { label: "500,000 rows as CSV: until the first byte", unit: "s", digits: 2, worse: 0.3, least: 0.05 },
  largeSeconds: { label: "500,000 rows as CSV: until the end", unit: "s", digits: 2, worse: 0.25, least: 0.2 },
  largeMemory: {
    label: "500,000 rows as CSV: highest memory of the application",
    unit: "MB",
    digits: 1,
    worse: 0.15,
    least: 5,
    target: 256,
  },
  afterMemory: {
    label: "10 seconds after the work: memory of the application",
    unit: "MB",
    digits: 1,
    worse: 0.25,
    least: 10,
  },
  failures: { label: "Requests that failed", unit: "", digits: 0 },
} satisfies Record<string, Metric>;

export type Name = keyof typeof metrics;
export type Round = Partial<Record<Name, number>>;
export const names = Object.keys(metrics) as Name[];

export function quantile(values: readonly number[], part: number): number {
  const sorted = [...values].sort((a, b) => a - b);
  const at = (sorted.length - 1) * part;
  const [below = NaN, above = NaN] = [sorted[Math.floor(at)], sorted[Math.ceil(at)]];
  return below + (above - below) * (at - Math.floor(at));
}
export const median = (values: readonly number[]) => quantile(values, 0.5);

export type Verdict = "fails" | "worse" | "better" | "same" | "unknown";

/** So many rounds are needed before a difference can count. */
export const leastRounds = 5;

/**
 * Compares two versions that took turns on one machine. A pair is one round of each, right after each other. A difference
 * counts if the medians are further apart than the limit of the metric, and all pairs but one say the same.
 */
export function judge(
  name: Name,
  pairs: readonly { before: number; after: number }[],
): { change: number; verdict: Verdict } {
  const { worse, fails, least = 0, isMoreBetter }: Metric = metrics[name];
  const [before, after] = [median(pairs.map((pair) => pair.before)), median(pairs.map((pair) => pair.after))];
  const change = before === after ? 0 : after / before - 1;
  // The size of an image is the same each time, so one pair says it all.
  const isExact = name === "download" || name === "disk";
  if (worse === undefined || Number.isNaN(change) || (!isExact && pairs.length < leastRounds)) {
    return { change, verdict: "unknown" };
  }
  const direction = Math.sign(change);
  const agree = pairs.filter((pair) => Math.sign(pair.after - pair.before) === direction).length;
  if (Math.abs(change) <= worse || Math.abs(after - before) <= least || agree < (isExact ? 1 : pairs.length - 1)) {
    return { change, verdict: "same" };
  }
  if (direction > 0 === (isMoreBetter === true)) {
    return { change, verdict: "better" };
  }
  return { change, verdict: fails !== undefined && Math.abs(change) > fails ? "fails" : "worse" };
}
