/*
 * Reads the result of EXPLAIN (FORMAT JSON, VERBOSE), with or without ANALYZE. Its fields
 * depend on the options and on the version of PostgreSQL, so each one can be absent.
 * Without VERBOSE the schemas of the tables are missing, and so are warnings about their size.
 */

export interface PlanWarning {
  kind: "misestimate" | "sequential-scan" | "foreign-scan";
  message: string;
}

export interface PlanStep {
  /** 0 for the last step of the query, which is the first of the plan. */
  depth: number;
  /** Such as "Hash Join" or "Index Scan on orders o". */
  title: string;
  /** Such as "Filter: (total > 5)". */
  details: readonly string[];
  startupCost: number | undefined;
  totalCost: number | undefined;
  /** Rows of one run of the step. In a parallel step, those of one process. */
  estimatedRows: number | undefined;
  /** Present after ANALYZE. */
  actual?: {
    /** The average of all runs. */
    rows: number;
    loops: number;
    /** Milliseconds until the step was complete, with the steps below. Absent with TIMING OFF. */
    time?: number;
    /** Without the steps below it. An approximation, above all in parallel queries. */
    ownTime?: number;
  };
  warnings: readonly PlanWarning[];
}

export interface Plan {
  /** With ANALYZE, which runs the query. */
  measured: boolean;
  /** The plan does not tell in which step a subquery ran, so that some own times are too long and others too short. */
  approximate: boolean;
  steps: readonly PlanStep[];
  planningTime: number | undefined;
  executionTime: number | undefined;
}

/** From this many rows on, reading all of a table is worth a warning. */
export const largeTable = 100_000;
/** The same for a table of another database, whose rows all travel here. */
export const largeForeignTable = 10_000;
const misestimateFactor = 10;
/** A wrong estimate of few rows does not change a plan. */
const misestimateRows = 100;

type Json = Readonly<Record<string, unknown>>;
const isObject = (value: unknown): value is Json =>
  typeof value === "object" && value !== null && !Array.isArray(value);
const numberIn = (node: Json, key: string) => (typeof node[key] === "number" ? node[key] : undefined);
const textIn = (node: Json, key: string) => (typeof node[key] === "string" ? node[key] : undefined);

const detailKeys = [
  "Index Cond",
  "Recheck Cond",
  "Hash Cond",
  "Merge Cond",
  "Join Filter",
  "Filter",
  "One-Time Filter",
  "Order By",
  "TID Cond",
  "Cache Key",
  "Sort Key",
  "Group Key",
  "Remote SQL",
];

export const formatCount = (value: number) => value.toLocaleString("en", { maximumFractionDigits: value < 10 ? 2 : 0 });

function titleOf(node: Json): string {
  const type = textIn(node, "Node Type") ?? "Unknown step";
  // Several tables that the other database joins or summarizes by itself.
  const relations = textIn(node, "Relations");
  if (relations !== undefined) {
    return `${type} of ${relations}`;
  }
  const relation = textIn(node, "Relation Name") ?? textIn(node, "CTE Name") ?? textIn(node, "Function Name");
  const schema = textIn(node, "Schema");
  const alias = textIn(node, "Alias");
  const index = textIn(node, "Index Name");
  const join = textIn(node, "Join Type");
  const strategy = textIn(node, "Strategy");
  let title = type;
  if (type === "Aggregate" && strategy !== undefined && strategy !== "Plain") {
    title = strategy === "Sorted" ? "Group Aggregate" : `${strategy} Aggregate`;
  } else if (join !== undefined && join !== "Inner") {
    title = type === "Nested Loop" ? `Nested Loop ${join} Join` : type.replace(/ Join$/, ` ${join} Join`);
  }
  if (node["Parallel Aware"] === true) {
    title = `Parallel ${title}`;
  }
  if (index !== undefined) {
    title += ` using ${index}`;
  }
  if (relation !== undefined) {
    title += ` on ${schema === undefined || schema === "public" ? "" : `${schema}.`}${relation}`;
    if (alias !== undefined && alias !== relation) {
      title += ` ${alias}`;
    }
  }
  return title;
}

function detailsOf(node: Json): string[] {
  const details = detailKeys.flatMap((key) => {
    const value = node[key];
    const text = Array.isArray(value) ? value.filter((part) => typeof part === "string").join(", ") : value;
    return typeof text === "string" && text !== "" ? [`${key}: ${text}`] : [];
  });
  const removed = numberIn(node, "Rows Removed by Filter");
  if (removed !== undefined && removed > 0) {
    details.push(
      `Rows removed by the filter: ${formatCount(removed)}${(numberIn(node, "Actual Loops") ?? 1) > 1 ? " in each run" : ""}`,
    );
  }
  const disk = numberIn(node, "Sort Space Used");
  if (textIn(node, "Sort Space Type") === "Disk" && disk !== undefined) {
    details.push(`Sorted on disk: ${formatCount(disk)} KiB did not fit into memory`);
  }
  const workers = numberIn(node, "Workers Launched");
  if (workers !== undefined) {
    details.push(`Workers: ${String(workers)} of ${String(numberIn(node, "Workers Planned") ?? workers)}`);
  }
  const name = textIn(node, "Subplan Name");
  return name === undefined ? details : [name, ...details];
}

/**
 * How much of its rows a step is asked for. Below LIMIT or EXISTS it is only a part. The
 * plan does not always tell what a subquery is for, and then everything is only possible.
 */
type Reading = "all" | "maybe all" | "part";

function misestimate(estimated: number, actual: number, reads: Reading): PlanWarning | undefined {
  const factor = Math.max(estimated, 1) / Math.max(actual, 1);
  if (Math.abs(estimated - actual) < misestimateRows) {
    return undefined;
  }
  if (factor <= 1 / misestimateFactor) {
    return {
      kind: "misestimate",
      message: `${formatCount(Math.round(1 / factor))} times more rows than estimated. The plan may not fit. ANALYZE of the table updates its statistics.`,
    };
  }
  // A step that is stopped early has not returned everything.
  return factor >= misestimateFactor && reads === "all"
    ? {
        kind: "misestimate",
        message: `${formatCount(Math.round(factor))} times fewer rows than estimated. ANALYZE of the table updates its statistics.`,
      }
    : undefined;
}

/** The estimate of the catalog for a whole table, if it is known. The plan has the schema only with VERBOSE. */
export type TableRows = (schema: string, table: string) => number | undefined;

function sequentialScan(node: Json, processes: number, reads: Reading, tableRows: TableRows): PlanWarning | undefined {
  const table = textIn(node, "Relation Name");
  if (textIn(node, "Node Type") !== "Seq Scan" || table === undefined) {
    return undefined;
  }
  const loops = numberIn(node, "Actual Loops") ?? 0;
  const returned = numberIn(node, "Actual Rows");
  const removed = numberIn(node, "Rows Removed by Filter") ?? 0;
  // The loops of a parallel scan share one reading of the table.
  const read =
    returned === undefined || loops === 0
      ? undefined
      : (returned + removed) * (node["Parallel Aware"] === true ? Math.min(loops, processes) : 1);
  const schema = textIn(node, "Schema");
  const whole = Math.max(
    (schema === undefined ? undefined : tableRows(schema, table)) ?? 0,
    numberIn(node, "Plan Rows") ?? 0,
  );
  // What was measured is certain. Otherwise, a step that stops early may read only a little.
  const rows = read ?? (reads === "part" ? 0 : whole);
  if (rows < largeTable) {
    return undefined;
  }
  const count = `about ${formatCount(Number(rows.toPrecision(3)))} rows`;
  const runs = loops > processes ? ` in each of ${formatCount(loops)} runs` : "";
  let fact = `Reads all of ${table}, ${count}${runs}.`;
  if (reads !== "all") {
    fact = read === undefined ? `May read all of ${table}, ${count}.` : `Reads ${count} of ${table}${runs}.`;
  }
  return {
    kind: "sequential-scan",
    message: `${fact} ${
      node.Filter === undefined
        ? "The query has no condition on this table that an index could use."
        : "If the filter keeps only few of them, an index on its columns can help."
    }`,
  };
}

/** Whether a step gets a whole table from another database, instead of what the query needs of it. */
function foreignScan(node: Json, reads: Reading, tableRows: TableRows): PlanWarning | undefined {
  const table = textIn(node, "Relation Name");
  const remote = textIn(node, "Remote SQL");
  if (
    textIn(node, "Node Type") !== "Foreign Scan" ||
    table === undefined ||
    remote === undefined ||
    node.Relations !== undefined ||
    reads === "part"
  ) {
    return undefined;
  }
  // The names of columns come first, and those in quotes can be anything.
  if (/ (?:WHERE|LIMIT|GROUP BY) /.test(remote.replaceAll(/"(?:[^"]|"")*"/g, "x"))) {
    return undefined;
  }
  const rows =
    numberIn(node, "Actual Rows") ??
    Math.max(tableRows(textIn(node, "Schema") ?? "", table) ?? 0, numberIn(node, "Plan Rows") ?? 0);
  if (rows < largeForeignTable) {
    return undefined;
  }
  return {
    kind: "foreign-scan",
    message: `Reads all of ${table} from another database, about ${formatCount(Number(rows.toPrecision(3)))} rows. ${
      node.Filter === undefined
        ? "A filter on this table, or a join by a column with an index there, can make that less."
        : "The filter cannot run there, so it is applied here afterwards. One that compares a column with a value can."
    }`,
  };
}

/** Steps that read everything below them before they return a row. */
const isBlocking = (node: Json) =>
  node["Node Type"] === "Sort" ||
  node["Node Type"] === "Hash" ||
  (node["Node Type"] === "Aggregate" && node.Strategy !== "Sorted");

const childrenOf = (node: Json): readonly Json[] => (Array.isArray(node.Plans) ? node.Plans.filter(isObject) : []);

/** The name of a query in WITH, for the step that computes it. */
const namedQuery = (node: Json) => /^CTE (.*)$/s.exec(textIn(node, "Subplan Name") ?? "")?.[1];

/** A subquery that runs once, when the first step needs its value. */
const isInitPlan = (node: Json) => textIn(node, "Subplan Name")?.startsWith("InitPlan ") === true;

/** Whether one of the expressions of a step, not counting the steps below, contains a text. */
const mentions = (node: Json, found: (text: string) => boolean) =>
  Object.entries(node).some(
    ([key, value]) =>
      key !== "Subplan Name" &&
      (Array.isArray(value) ? value : [value]).some((text) => typeof text === "string" && found(text)),
  );

/** The time of all runs together, in every process. */
function totalTime(node: Json): number | undefined {
  const [time, loops] = [numberIn(node, "Actual Total Time"), numberIn(node, "Actual Loops")];
  return time === undefined || loops === undefined ? undefined : time * loops;
}

/**
 * The step in which a subquery ran, or undefined if the plan does not tell. PostgreSQL
 * lists the subquery at the top of its query, whichever step below needed it first.
 */
function stepThatRan(subquery: Json, top: Json): Json | undefined {
  const name = textIn(subquery, "Subplan Name") ?? "";
  // "InitPlan 1 (returns $0)" is used as "$0", and since PostgreSQL 17 "InitPlan 1" as "(InitPlan 1).col1".
  const values = /\(returns (.*)\)$/
    .exec(name)?.[1]
    ?.split(",")
    .map((value) => value.trim());
  const isUsed = (text: string) =>
    values === undefined
      ? text.includes(`(${name})`)
      : (text.match(/\$\d+/g) ?? []).some((value) => values.includes(value));

  function find(node: Json): readonly Json[] {
    if (node === subquery || numberIn(node, "Actual Loops") === 0) {
      return [];
    }
    const filter = textIn(node, "One-Time Filter");
    if (filter !== undefined && isUsed(filter)) {
      return [node];
    }
    const below = childrenOf(node).flatMap(find);
    if (below.length > 0) {
      // The other processes get the value from Gather. Otherwise the steps below run first.
      return textIn(node, "Node Type")?.startsWith("Gather") === true ? [node] : below;
    }
    return mentions(node, isUsed) ? [node] : [];
  }

  const [step, ...others] = find(top);
  // Times are rounded.
  const fits = step !== undefined && (totalTime(step) ?? 0) + 0.01 >= (totalTime(subquery) ?? 0);
  return fits && others.length === 0 ? step : undefined;
}

/** Whether several steps read the same query in WITH, each of which computes a part of it. */
function sharesNamedQuery(root: Json): boolean {
  const read = new Set<string>();
  const visit = (node: Json): boolean => {
    const name = textIn(node, "CTE Name");
    if (textIn(node, "Node Type") === "CTE Scan" && name !== undefined && (totalTime(node) ?? 0) > 0) {
      if (read.has(name)) {
        return true;
      }
      read.add(name);
    }
    return childrenOf(node).some(visit);
  };
  return visit(root);
}

/** Steps that never show their output, not even with VERBOSE. */
const withoutOutput = new Set(["Append", "Merge Append", "Recursive Union", "ModifyTable"]);

/** How much a subquery is asked for. `verbose` is whether the plan shows the output of steps. */
function readingOfSubquery(node: Json, child: Json, name: string, verbose: boolean): Reading {
  const uses = (text: string) => mentions(node, (expression) => expression.includes(text));
  // All rows are put into a hash table or an array.
  if (uses(`hashed ${name})`) || uses(`ARRAY(${name})`)) {
    return "all";
  }
  // PostgreSQL 17 and later show EXISTS, ANY and ALL, which end with the first row that decides them.
  const isCompared = mentions(node, (text) => text.includes(`(${name}).col`) && /\((?:ANY|ALL) \(/.test(text));
  // In every version, only the query of EXISTS returns no columns.
  const isExists =
    uses(`EXISTS(${name})`) ||
    (verbose && child.Output === undefined && !withoutOutput.has(textIn(child, "Node Type") ?? ""));
  return isExists || (isCompared && name.startsWith("SubPlan ")) ? "part" : "maybe all";
}

/** Whether a step may stop reading one of those below it before that has returned everything. */
function stopsReading(node: Json, child: Json): boolean {
  const type = textIn(node, "Node Type");
  if (type === "Nested Loop") {
    const inner = childrenOf(node).filter((other) => textIn(other, "Subplan Name") === undefined)[1];
    const join = textIn(node, "Join Type");
    return child === inner && (join === "Semi" || join === "Anti" || node["Inner Unique"] === true);
  }
  // Merging ends when one side does.
  return type === "Limit" || type === "Merge Join";
}

/**
 * How much is read of a query in WITH. It is listed below the top step of the query
 * around it, but computed as far as the steps that read it ask for.
 */
function readingOfNamed(name: string, top: Json, reads: Reading, verbose: boolean): Reading {
  const readers = (node: Json, own: Reading): readonly Reading[] =>
    textIn(node, "Node Type") === "CTE Scan" && textIn(node, "CTE Name") === name
      ? [own]
      : childrenOf(node).flatMap((child) =>
          readsNamed(child, name) ? readers(child, readingOf(node, child, own, verbose)) : [],
        );
  const found = readers(top, reads);
  return found.includes("all") ? "all" : found.length === 0 || found.includes("maybe all") ? "maybe all" : "part";
}

const readsNamed = (node: Json, name: string): boolean =>
  (textIn(node, "Node Type") === "CTE Scan" && textIn(node, "CTE Name") === name) ||
  childrenOf(node).some((child) => readsNamed(child, name));

/** What a step reads of one of those below it. `reads` is what is read of the step itself. */
function readingOf(node: Json, child: Json, reads: Reading, verbose: boolean): Reading {
  const named = namedQuery(child);
  if (named !== undefined) {
    return readingOfNamed(named, node, reads, verbose);
  }
  const subquery = textIn(child, "Subplan Name")?.replace(/ \(returns .*$/, "");
  if (subquery !== undefined) {
    return readingOfSubquery(node, child, subquery, verbose);
  }
  if (stopsReading(node, child)) {
    return "part";
  }
  return isBlocking(node) ? "all" : reads;
}

const showsOutput = (node: Json): boolean => node.Output !== undefined || childrenOf(node).some(showsOutput);

/** Accepts the parsed JSON, or undefined is returned if it is not a plan. */
export function readPlan(json: unknown, tableRows: TableRows = () => undefined): Plan | undefined {
  const root: unknown = Array.isArray(json) ? json[0] : json;
  if (!isObject(root) || !isObject(root.Plan)) {
    return undefined;
  }
  const steps: PlanStep[] = [];
  /** The time of each query in WITH, which its first readers include in theirs. */
  const namedTimes = new Map<string, number>();
  /** The time of subqueries by the step that ran them. */
  const subqueryTimes = new Map<Json, number>();
  let approximate = sharesNamedQuery(root.Plan);
  const verbose = showsOutput(root.Plan);

  /** Returns the elapsed time, and whether the estimate is wrong. `processes` is how many share the loops. */
  function visit(node: Json, depth: number, processes: number, reads: Reading): { time: number; wrong: boolean } {
    const loops = numberIn(node, "Actual Loops");
    const rows = numberIn(node, "Actual Rows");
    const estimatedRows = numberIn(node, "Plan Rows");
    const total = totalTime(node);
    const time = total === undefined ? undefined : total / Math.min(processes, Math.max(loops ?? 1, 1));

    const step: PlanStep = {
      depth,
      title: titleOf(node),
      details: detailsOf(node),
      startupCost: numberIn(node, "Startup Cost"),
      totalCost: numberIn(node, "Total Cost"),
      estimatedRows,
      warnings: [],
    };
    const at = steps.push(step) - 1;

    const type = textIn(node, "Node Type") ?? "";
    const launched = numberIn(node, "Workers Launched");
    const below = launched === undefined ? processes : launched + 1;
    const children = childrenOf(node);
    for (const child of children) {
      const spent = isInitPlan(child) ? (totalTime(child) ?? 0) : 0;
      if (spent > 0) {
        const step = stepThatRan(child, node);
        approximate ||= step === undefined;
        subqueryTimes.set(step ?? node, (subqueryTimes.get(step ?? node) ?? 0) + spent);
      }
    }
    const visited = children.map((child) =>
      visit(child, depth + 1, isInitPlan(child) ? 1 : below, readingOf(node, child, reads, verbose)),
    );
    // Queries in WITH and subqueries that run once are counted in the steps that need them.
    let timeBelow =
      (subqueryTimes.get(node) ?? 0) +
      visited.reduce((sum, { time: spent }, index) => {
        const child = children[index];
        return child !== undefined && (isInitPlan(child) || namedQuery(child) !== undefined) ? sum : sum + spent;
      }, 0);
    if (type === "CTE Scan" && time !== undefined) {
      const name = textIn(node, "CTE Name") ?? "";
      const included = Math.min(namedTimes.get(name) ?? 0, time);
      namedTimes.set(name, (namedTimes.get(name) ?? 0) - included);
      timeBelow += included;
    }
    const subplan = namedQuery(node);
    if (subplan !== undefined) {
      namedTimes.set(subplan, time ?? 0);
    }

    const wrong =
      rows === undefined ||
      loops === undefined ||
      loops === 0 ||
      estimatedRows === undefined ||
      type === "BitmapAnd" ||
      type === "BitmapOr"
        ? undefined
        : misestimate(estimatedRows, rows, reads);

    const warnings = [
      // A wrong estimate spreads to the steps above. Only its origin is worth reading.
      visited.some((child) => child.wrong) ? undefined : wrong,
      loops === 0 ? undefined : sequentialScan(node, processes, reads, tableRows),
      loops === 0 ? undefined : foreignScan(node, reads, tableRows),
    ].filter((warning) => warning !== undefined);
    steps[at] = {
      ...step,
      warnings,
      ...(rows !== undefined &&
        loops !== undefined && {
          actual: { rows, loops, ...(time !== undefined && { time, ownTime: Math.max(time - timeBelow, 0) }) },
        }),
    };
    return { time: time ?? 0, wrong: wrong !== undefined };
  }

  visit(root.Plan, 0, 1, "all");
  return {
    measured: steps.some(({ actual }) => actual !== undefined),
    approximate,
    steps,
    planningTime: numberIn(root, "Planning Time"),
    executionTime: numberIn(root, "Execution Time"),
  };
}
