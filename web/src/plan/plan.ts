/*
 * Reads the result of EXPLAIN (FORMAT JSON), with or without ANALYZE. Its fields
 * depend on the options and on the version of PostgreSQL, so each one can be absent.
 */

export interface PlanWarning {
  kind: "misestimate" | "sequential-scan";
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
  steps: readonly PlanStep[];
  planningTime: number | undefined;
  executionTime: number | undefined;
}

/** From this many rows on, reading all of a table is worth a warning. */
export const largeTable = 100_000;
const misestimateFactor = 10;
/** A wrong estimate of few rows does not change a plan. */
const misestimateRows = 100;

type Json = Readonly<Record<string, unknown>>;
const isObject = (value: unknown): value is Json => typeof value === "object" && value !== null && !Array.isArray(value);
const numberIn = (node: Json, key: string) => (typeof node[key] === "number" ? node[key] : undefined);
const textIn = (node: Json, key: string) => (typeof node[key] === "string" ? node[key] : undefined);

const detailKeys = [
  "Index Cond", "Recheck Cond", "Hash Cond", "Merge Cond", "Join Filter", "Filter", "One-Time Filter", "Order By", "TID Cond", "Cache Key", "Sort Key", "Group Key",
];

export const formatCount = (value: number) => value.toLocaleString("en", { maximumFractionDigits: value < 10 ? 2 : 0 });

function titleOf(node: Json): string {
  const type = textIn(node, "Node Type") ?? "Unknown step";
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
    details.push(`Rows removed by the filter: ${formatCount(removed)}${(numberIn(node, "Actual Loops") ?? 1) > 1 ? " in each run" : ""}`);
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

function misestimate(estimated: number, actual: number, stopsEarly: boolean): PlanWarning | undefined {
  const factor = Math.max(estimated, 1) / Math.max(actual, 1);
  if (Math.abs(estimated - actual) < misestimateRows) {
    return undefined;
  }
  if (factor <= 1 / misestimateFactor) {
    return {
      kind: "misestimate",
      message: `${formatCount(Math.round(1 / factor))} times more rows than estimated. The plan may not suit them. ANALYZE of the table updates its statistics.`,
    };
  }
  // Below LIMIT a step stops before it has returned everything.
  return factor >= misestimateFactor && !stopsEarly
    ? {
        kind: "misestimate",
        message: `${formatCount(Math.round(factor))} times fewer rows than estimated. ANALYZE of the table updates its statistics.`,
      }
    : undefined;
}

/** The estimate of the catalog for a whole table, if it is known. */
export type TableRows = (schema: string | undefined, table: string) => number | undefined;

function sequentialScan(node: Json, processes: number, stopsEarly: boolean, tableRows: TableRows): PlanWarning | undefined {
  const table = textIn(node, "Relation Name");
  if (textIn(node, "Node Type") !== "Seq Scan" || table === undefined) {
    return undefined;
  }
  const loops = numberIn(node, "Actual Loops") ?? 0;
  const returned = numberIn(node, "Actual Rows");
  const removed = numberIn(node, "Rows Removed by Filter") ?? 0;
  // The loops of a parallel scan share one reading of the table.
  const read = returned === undefined || loops === 0 ? undefined : (returned + removed) * (node["Parallel Aware"] === true ? Math.min(loops, processes) : 1);
  // Below LIMIT it reads only as far as needed.
  const rows = stopsEarly
    ? (read ?? 0)
    : Math.max(tableRows(textIn(node, "Schema"), table) ?? 0, read ?? numberIn(node, "Plan Rows") ?? 0);
  if (rows < largeTable) {
    return undefined;
  }
  return {
    kind: "sequential-scan",
    message: `Reads all of ${table}, about ${formatCount(Number(rows.toPrecision(3)))} rows. ${
      node.Filter === undefined
        ? "The query has no condition on this table that an index could use."
        : "If the filter keeps only few of them, an index on its columns can help."
    }`,
  };
}

/** Steps that read everything below them before they return a row. */
const isBlocking = (node: Json) =>
  node["Node Type"] === "Sort" ||
  node["Node Type"] === "Hash" ||
  (node["Node Type"] === "Aggregate" && node.Strategy !== "Sorted");

/** Accepts the parsed JSON, or undefined is returned if it is not a plan. */
export function readPlan(json: unknown, tableRows: TableRows = () => undefined): Plan | undefined {
  const root: unknown = Array.isArray(json) ? json[0] : json;
  if (!isObject(root) || !isObject(root.Plan)) {
    return undefined;
  }
  const steps: PlanStep[] = [];
  /** The time of each query in WITH, which its first readers include in theirs. */
  const namedTimes = new Map<string, number>();

  /** Returns the elapsed time, and whether the estimate is wrong. `processes` is how many share the loops. */
  function visit(node: Json, depth: number, processes: number, stopsEarly: boolean): { time: number; wrong: boolean } {
    const loops = numberIn(node, "Actual Loops");
    const rows = numberIn(node, "Actual Rows");
    const perLoop = numberIn(node, "Actual Total Time");
    const estimatedRows = numberIn(node, "Plan Rows");
    const time = perLoop === undefined || loops === undefined ? undefined : (perLoop * loops) / Math.min(processes, Math.max(loops, 1));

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
    const stopsBelow = type === "Limit" || (stopsEarly && !isBlocking(node));
    const children = Array.isArray(node.Plans) ? node.Plans.filter(isObject) : [];
    const visited = children.map((child) => visit(child, depth + 1, below, stopsBelow));
    let timeBelow = visited.reduce((sum, child) => sum + child.time, 0);
    for (const [index, child] of children.entries()) {
      const name = /^CTE (.*)$/s.exec(textIn(child, "Subplan Name") ?? "")?.[1];
      if (name !== undefined) {
        timeBelow -= visited[index]?.time ?? 0;
      }
    }
    if (type === "CTE Scan" && time !== undefined) {
      const name = textIn(node, "CTE Name") ?? "";
      const included = Math.min(namedTimes.get(name) ?? 0, time);
      namedTimes.set(name, (namedTimes.get(name) ?? 0) - included);
      timeBelow += included;
    }
    const subplan = /^CTE (.*)$/s.exec(textIn(node, "Subplan Name") ?? "")?.[1];
    if (subplan !== undefined) {
      namedTimes.set(subplan, time ?? 0);
    }

    const wrong =
      rows === undefined || loops === undefined || loops === 0 || estimatedRows === undefined || type === "BitmapAnd" || type === "BitmapOr"
        ? undefined
        : misestimate(estimatedRows, rows, stopsEarly);

    const warnings = [
      // A wrong estimate spreads to the steps above. Only its origin is worth reading.
      visited.some((child) => child.wrong) ? undefined : wrong,
      loops === 0 ? undefined : sequentialScan(node, processes, stopsEarly, tableRows),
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

  visit(root.Plan, 0, 1, false);
  return {
    measured: steps.some(({ actual }) => actual !== undefined),
    steps,
    planningTime: numberIn(root, "Planning Time"),
    executionTime: numberIn(root, "Execution Time"),
  };
}
