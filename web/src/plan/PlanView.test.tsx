import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { readPlan } from "./plan";
import { PlanView } from "./PlanView";

const estimated = [
  {
    Plan: {
      "Node Type": "Sort",
      "Startup Cost": 10,
      "Total Cost": 12.5,
      "Plan Rows": 20,
      "Sort Key": ["o.total DESC", "o.id"],
      Plans: [
        { "Node Type": "Seq Scan", "Relation Name": "orders", Schema: "sales", Alias: "o", "Total Cost": 9, "Plan Rows": 20, Filter: "(total > 5)" },
      ],
    },
  },
];

const step = (type: string, more: Record<string, unknown> = {}) => ({ "Node Type": type, "Plan Rows": 10, "Total Cost": 1, ...more });
const run = (rows: number, time: number, loops = 1) => ({ "Actual Rows": rows, "Actual Total Time": time, "Actual Loops": loops });
const steps = (plan: unknown, ...rest: [((schema: string | undefined, table: string) => number | undefined)?]) =>
  readPlan([{ Plan: plan }], ...rest)?.steps ?? [];

describe("readPlan", () => {
  it("lists the steps with their depth, names and conditions", () => {
    const plan = readPlan(estimated);
    expect(plan?.measured).toBe(false);
    expect(plan?.steps.map(({ depth, title, details }) => ({ depth, title, details }))).toEqual([
      { depth: 0, title: "Sort", details: ["Sort Key: o.total DESC, o.id"] },
      { depth: 1, title: "Seq Scan on sales.orders o", details: ["Filter: (total > 5)"] },
    ]);
  });

  it("names joins and aggregates as the text format does", () => {
    const titles = steps(
      step("Aggregate", { Strategy: "Hashed", Plans: [step("Hash Join", { "Join Type": "Left", Plans: [step("Nested Loop", { "Join Type": "Inner" })] })] }),
    ).map(({ title }) => title);
    expect(titles).toEqual(["Hashed Aggregate", "Hash Left Join", "Nested Loop"]);
  });

  it("separates the own time of a step, counting every run", () => {
    const [outer, inner] = steps(step("Nested Loop", { ...run(10, 50), Plans: [step("Index Scan", run(1, 0.2, 100))] }));
    expect(outer?.actual).toMatchObject({ time: 50, ownTime: 30 });
    expect(inner?.actual).toMatchObject({ time: 20, ownTime: 20, loops: 100 });
  });

  it("does not add up the time of parallel processes", () => {
    const [gather, scan] = steps(
      step("Gather", { ...run(30, 100), "Workers Launched": 2, "Workers Planned": 2, Plans: [step("Seq Scan", run(10, 90, 3))] }),
    );
    expect(scan?.actual?.time).toBeCloseTo(90);
    expect(gather?.actual?.ownTime).toBeCloseTo(10);
  });

  it("counts the time of a query in WITH once", () => {
    const own = steps(
      step("Aggregate", {
        ...run(1, 102),
        Plans: [
          step("Seq Scan", { ...run(10, 100), "Subplan Name": "CTE x" }),
          step("CTE Scan", { ...run(10, 101), "CTE Name": "x" }),
        ],
      }),
    ).map(({ actual }) => actual?.ownTime);
    expect(own).toEqual([1, 100, 1]);
  });

  it("warns about estimates that are far off, in both directions", () => {
    const [step1] = steps(step("Index Scan", run(5000, 1)));
    expect(step1?.warnings[0]?.message).toMatch(/^500 times more rows/);
    const [step2] = steps(step("Index Scan", { ...run(2, 1), "Plan Rows": 4000 }));
    expect(step2?.warnings[0]?.message).toMatch(/^2,000 times fewer rows/);
  });

  it.each([
    ["few rows", step("Index Scan", { ...run(90, 1), "Plan Rows": 1 })],
    ["a bitmap, whose rows are not counted", step("BitmapAnd", { ...run(0, 1), "Plan Rows": 5000 })],
    ["a step that never ran", step("Index Scan", { ...run(0, 0, 0), "Plan Rows": 9000 })],
  ])("does not warn about the estimate of %s", (_, plan) => {
    expect(steps(plan)[0]?.warnings).toEqual([]);
  });

  it("expects fewer rows below a limit, but not below a sort", () => {
    const scan = step("Index Scan", { ...run(10, 1), "Plan Rows": 100_000 });
    expect(steps(step("Limit", { ...run(10, 1), Plans: [scan] }))[1]?.warnings).toEqual([]);
    const grouped = step("Aggregate", { Strategy: "Sorted", ...run(10, 1), Plans: [scan] });
    expect(steps(step("Limit", { ...run(10, 1), Plans: [grouped] }))[2]?.warnings).toEqual([]);
    const sorted = steps(step("Limit", { ...run(10, 1), Plans: [step("Sort", { ...run(10, 1), Plans: [scan] })] }));
    expect(sorted[2]?.warnings).toHaveLength(1);
  });

  it("reports a wrong estimate only where it starts", () => {
    const found = steps(step("Sort", { ...run(5000, 2), Plans: [step("Index Scan", run(5000, 1))] }));
    expect(found.map(({ warnings }) => warnings.length)).toEqual([0, 1]);
  });

  it("warns about reading all of a large table", () => {
    const scan = step("Seq Scan", { "Relation Name": "events", Filter: "(kind = 1)" });
    expect(steps(scan)[0]?.warnings).toEqual([]);
    expect(steps(scan, () => 2_000_000)[0]?.warnings[0]?.message).toMatch(/Reads all of events, about 2,000,000 rows.*index/);
    const measured = step("Seq Scan", { "Relation Name": "events", ...run(10, 5), "Rows Removed by Filter": 300_000 });
    expect(steps(measured)[0]?.warnings[0]?.message).toContain("about 300,000 rows");
  });

  it("does not warn about a scan that a limit stops, or add up equal scans of parallel processes", () => {
    const scan = step("Seq Scan", { "Relation Name": "events" });
    expect(steps(step("Limit", { Plans: [scan] }), () => 2_000_000)[1]?.warnings).toEqual([]);
    const each = step("Seq Scan", { "Relation Name": "small", ...run(50_000, 1, 3), "Plan Rows": 50_000, "Parallel Aware": false });
    expect(steps(step("Gather", { ...run(1, 1), "Workers Launched": 2, Plans: [each] }))[1]?.warnings).toEqual([]);
  });

  it.each([null, "text", [], [{}], { Plan: 1 }])("refuses %j", (json) => {
    expect(readPlan(json)).toBeUndefined();
  });
});

describe("PlanView", () => {
  it("says that the query did not run, and has no columns for measurements", () => {
    const { container } = render(<PlanView plan={estimated} />);
    expect(container.textContent).toContain("The query did not run");
    expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual(["Step", "Estimated rows", "Cost"]);
  });

  it("says that ANALYZE ran the query, and compares the rows", () => {
    const { container } = render(
      <PlanView plan={[{ Plan: step("Index Scan", run(5000, 12.345)), "Execution Time": 13, "Planning Time": 0.5 }]} />,
    );
    expect(container.textContent).toContain("Measured with ANALYZE, which ran the query. It took 13 ms, and 0.5 ms to plan.");
    const cells = within(screen.getByRole("row", { name: /Index Scan/ })).getAllByRole("cell");
    expect(cells.map(({ textContent }) => textContent)).toEqual(["12 ms", "12 ms", "5,000", "10", "1"]);
  });

  it("shows a message instead of something else than a plan", () => {
    render(<PlanView plan={{ rows: 1 }} />);
    expect(screen.getByRole("alert").textContent).toContain("The plan cannot be shown");
  });
});
