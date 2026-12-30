import { expect, it } from "vitest";

import { type Period, resultFromColumns, type ResultSet, type Value } from "../results/resultSet";
import saved from "./missingCases.json";
import { type ChartSpec, prepareChart } from "./model";

// internal/reports, which draws the pictures of emails, has the same cases.
const cases = saved as readonly {
  name: string;
  type: ChartSpec["type"];
  period?: Period;
  limited?: boolean;
  rows: readonly (readonly Value[])[];
  note: string;
}[];

it.each(cases)("says that periods have no rows: $name", ({ type, period, limited = false, rows, note }) => {
  const names = ["a", "b"].slice(0, (rows[0]?.length ?? 1) - 1);
  const result = resultFromColumns(
    [
      {
        name: "at",
        type: period === "hour" ? "timestamp with time zone" : "date",
        ...(period === undefined ? {} : { period }),
      },
      ...names.map((name) => ({ name, type: "integer" })),
    ],
    ["at", ...names].map((_, column) => rows.map((row) => row[column] ?? null)),
  );
  const said = (changes: Partial<ResultSet>) => {
    const prepared = prepareChart(
      { ...result, ...changes },
      { type, x: "at", series: names.map((column) => ({ column })) },
    );
    return prepared.state === "ready" ? prepared.notes.filter((each) => each.includes("no rows")) : prepared;
  };
  expect(said({ limited })).toEqual(note === "" ? [] : [note]);
  // An email has no picture of a cut result.
  expect(said({ truncated: true })).toEqual([]);
});
