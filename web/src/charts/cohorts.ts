import { isNumeric, type ResultSet, type Value } from "../results/resultSet";
import { createFormat, type FormatSpec } from "./format";
import { type ChartType, cohortColumns, kindOf } from "./kinds";
import type { ChartSpec, PivotTable, PreparedChart } from "./model";
import { crossTable, type Heading, inOrder } from "./table";

const numeric: readonly string[] = ["people_in_cohort", "periods_later", "people", "percent"];

/** Whether a result has all of them, each one once. */
export const hasCohorts = ({ columns }: Pick<ResultSet, "columns">) =>
  cohortColumns.every((name) => {
    const found = columns.filter((column) => column.name === name);
    return found.length === 1 && (!numeric.includes(name) || isNumeric(found[0]?.type ?? ""));
  });

/** Whether a kind can draw them too. A slice, a single number or a place would say nothing about them. */
export const drawsCohorts = (type: ChartType) =>
  type === "cohort" || (kindOf(type).groups !== undefined && !kindOf(type).located && kindOf(type).series !== 1);

/** Said where the kinds are chosen, and in place of a chart that would be wrong. */
export const whyNotCohorts =
  "Pies, treemaps, sunbursts, KPI cards, maps, stacks and totals are not for cohorts: percents of different cohorts cannot be added up, and one number does not stand for all.";

/** Whether a chart gives every cohort and period a mark of its own. FitsCohorts in internal/questions/visualization.go is the same. */
export function fitsCohorts({
  type,
  x,
  group,
  stacked,
  totals,
}: Pick<ChartSpec, "type" | "x" | "group" | "stacked" | "totals">): boolean {
  if (type === "cohort") {
    return true;
  }
  const areInPlace =
    (x === "periods_later" && group === "cohort") ||
    (kindOf(type).totals && x === "cohort" && group === "periods_later");
  return (
    drawsCohorts(type) &&
    areInPlace &&
    !(kindOf(type).stacks && stacked === true) &&
    !(kindOf(type).totals && totals !== false)
  );
}

const isTrue = (value: Value) => value === "t" || value === "true";

/** A few are not nobody, and nearly all are not all. */
const writePercent = (percent: number, format: { number: (text: string) => string }) =>
  percent > 0 && percent < 0.1
    ? `< ${format.number("0.1")}`
    : percent > 99.9 && percent < 100
      ? `> ${format.number("99.9")}`
      : format.number(String(Math.round(percent * 10) / 10));

/** The cohorts as a pivot table: a row for each, with how many it has, and a column for each period after it. */
export function prepareCohorts(result: ResultSet, shown: string, spec: FormatSpec | undefined): PreparedChart {
  if (!hasCohorts(result)) {
    return {
      state: "incompatible",
      reason: `Cohorts need the columns ${cohortColumns.join(", ")}, with numbers in ${numeric.join(", ")}.`,
    };
  }
  const at = (name: (typeof cohortColumns)[number]) => result.columns.findIndex((column) => column.name === name);
  const [cohort, size, later, people, , over] = cohortColumns.map(at) as [
    number,
    number,
    number,
    number,
    number,
    number,
  ];
  const isPercent = shown === "percent";
  const plain = createFormat({ ...(spec?.dates === undefined ? {} : { dates: spec.dates }) });
  const percents = createFormat({ suffix: "%" });
  const table = crossTable(result, cohort, later, plain);
  const rowAt = (row: Heading, column: Heading) => table.cells.get(row)?.get(column)?.[0];
  const isOver = (row: number) => isTrue(result.value(row, over));
  const number = (row: number, column: number) => Number(result.value(row, column) ?? 0);
  const write = (value: number) =>
    isPercent ? writePercent(value, percents) : plain.number(String(Math.round(value * 10) / 10));
  const period = result.columns[cohort]?.period ?? "period";
  const columns = inOrder(table.columns, result.columns[later]?.type ?? "integer");

  // Each cohort counts by its size: this is the share of all people who could have come back, and not the average of shares.
  const averages = result.truncated
    ? undefined
    : new Map(
        columns.map((column) => {
          const rows = table.rows.flatMap((row) => rowAt(row, column) ?? []).filter(isOver);
          const sum = (index: number) => rows.reduce((total, row) => total + number(row, index), 0);
          return [
            column,
            {
              rows,
              value:
                rows.length === 0 ? undefined : isPercent ? (100 * sum(people)) / sum(size) : sum(people) / rows.length,
            },
          ];
        }),
      );
  const [start] = columns;
  const started = (start === undefined ? undefined : averages?.get(start)?.rows) ?? [];
  const hasUnfinished = Array.from({ length: result.rowCount }, (_, row) => row).some((row) => !isOver(row));
  const heading = (index: number) => result.columns[index]?.title ?? result.columns[index]?.name ?? "";

  const chart: PivotTable = {
    type: "pivot",
    rowLabel: heading(cohort),
    columnLabel: heading(later).toLowerCase(),
    rows: table.rows,
    columns,
    // Short, because it stands beside the name of the rows.
    values: [isPercent ? "Percent" : "People"],
    cell: (row, column) => {
      const found = rowAt(row, column);
      // The percent of the result is rounded, so that one of 30,000 people would be nobody.
      return found === undefined
        ? undefined
        : isPercent
          ? String((100 * number(found, people)) / number(found, size))
          : result.value(found, people);
    },
    write: (text) => write(Number(text)),
    // A click on a cell does nothing yet, see docs/adr/0051.
    partAt: () => undefined,
    shade: (_, __, row, column) => {
      const found = rowAt(row, column);
      return found === undefined || !isOver(found)
        ? undefined
        : { share: Math.min(number(found, people) / number(found, size), 1), isBelow: false };
    },
    pale: (row, column) => {
      const found = rowAt(row, column);
      return found === undefined || isOver(found) ? undefined : `this ${period} is not over yet`;
    },
    beside: {
      label: heading(size),
      ofRow: (row) => plain.number(result.value(row.row, size) ?? ""),
      total:
        averages === undefined || started.length === 0
          ? ""
          : plain.number(
              String(Math.round((started.reduce((sum, row) => sum + number(row, size), 0) / started.length) * 10) / 10),
            ),
    },
    totals: averages && {
      label: "Average",
      ofColumn: (column) => {
        const value = averages.get(column)?.value;
        return value === undefined ? undefined : String(value);
      },
    },
    format: plain,
  };
  return {
    state: "ready",
    chart,
    notes: [
      ...(hasUnfinished
        ? [
            `Pale numbers are of a ${period} that is not over yet.${averages === undefined ? "" : " The averages leave them out."}`,
          ]
        : []),
      ...(result.truncated ? ["There are no averages, because rows are missing."] : []),
    ],
  };
}
