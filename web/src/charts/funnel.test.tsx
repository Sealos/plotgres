import { render, screen, within } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { Funnel } from "./Funnel";
import { type FunnelChart, mostSteps } from "./funnelModel";
import { prepareChart } from "./model";
import { PartContext } from "./part";

const prepare = (
  values: readonly Value[],
  names: readonly Value[] = values.map((_, index) => `Step ${String(index + 1)}`),
  type = "bigint",
) =>
  prepareChart(
    resultFromColumns(
      [
        { name: "step", type: "text" },
        { name: "visitors", type },
      ],
      [names, values],
    ),
    { type: "funnel", x: "step", series: [{ column: "visitors" }] },
  );

function ready(...given: Parameters<typeof prepare>): FunnelChart & { notes: readonly string[] } {
  const prepared = prepare(...given);
  if (prepared.state !== "ready" || prepared.chart.type !== "funnel") {
    throw new Error(`The funnel is ${prepared.state}`);
  }
  return { ...prepared.chart, notes: prepared.notes };
}

it("says how many are left of the first step and of the one before, in the order of the rows", () => {
  const { steps, notes } = ready(["2000", "500", "400"], ["Visit", "Basket", "Order"]);
  expect(steps.map(({ label, value, size, ofFirst, ofBefore }) => [label, value, size, ofFirst, ofBefore])).toEqual([
    ["Visit", "2000", 1, undefined, undefined],
    ["Basket", "500", 0.25, "25%", "25%"],
    ["Order", "400", 0.2, "20%", "80%"],
  ]);
  expect(notes).toEqual([]);
});

it("keeps the order if a step has more than the one before, and says so", () => {
  const { steps, notes } = ready(["10", "40", "20"]);
  expect(steps.map(({ size, ofFirst }) => [size, ofFirst])).toEqual([
    [0.25, undefined],
    [1, "400%"],
    [0.5, "200%"],
  ]);
  expect(notes).toEqual([expect.stringContaining("more than the one before it")]);
});

it("makes a few not nobody, and nearly all not all", () => {
  expect(ready(["1000000", "999999", "1"]).steps.map(({ ofFirst }) => ofFirst)).toEqual([
    undefined,
    "> 99.9%",
    "< 0.1%",
  ]);
});

it("has no shares of nothing and of what is not known", () => {
  expect(ready(["0", "0"]).steps.map(({ size, ofFirst }) => [size, ofFirst])).toEqual([
    [0, undefined],
    [0, undefined],
  ]);
  const { steps, notes } = ready(["10", null, "5"]);
  expect(steps.map(({ ofFirst, ofBefore }) => [ofFirst, ofBefore])).toEqual([
    [undefined, undefined],
    [undefined, undefined],
    ["50%", undefined],
  ]);
  expect(notes).toEqual([expect.stringContaining("1 step has no number")]);
});

it("keeps steps with the same name apart, and shares of large numbers exact", () => {
  expect(
    ready(["90071992547409930", "45035996273704965"], ["Again", "Again"]).steps.map(({ ofFirst }) => ofFirst),
  ).toEqual([undefined, "50%"]);
});

it("refuses numbers below zero, and draws no more steps than anybody reads", () => {
  expect(prepare(["5", "-1"])).toMatchObject({
    state: "incompatible",
    reason: expect.stringContaining("below zero") as string,
  });
  const { steps, notes } = ready(Array.from({ length: mostSteps + 20 }, () => "1"));
  expect(steps).toHaveLength(mostSteps);
  expect(notes).toEqual([`Showing the first ${String(mostSteps)} of 120 steps. The table has them all.`]);
});

it("is a list that says everything in words, whose steps can be chosen with the keyboard", () => {
  const choose = vi.fn();
  const chart = ready(["200", "100", "50"], ["Visit", "Basket", "Order"]);
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <Funnel chart={chart} />
    </PartContext>,
  );
  const steps = within(screen.getByRole("list", { name: "Funnel of visitors, with 3 steps" })).getAllByRole("listitem");
  expect(steps.map((step) => step.textContent)).toEqual([
    "Visit200",
    "Basket10050% of the first step",
    "Order5025% of the first step, 50% of the step before",
  ]);
  screen.getByRole("button", { name: "Order: 50, 25% of the first step, 50% of the step before. Drill down" }).click();
  expect(choose).toHaveBeenCalledWith(expect.objectContaining({ rows: [2], label: "Order" }), expect.anything());
});
