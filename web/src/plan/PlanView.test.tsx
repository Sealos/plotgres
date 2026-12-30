import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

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
        {
          "Node Type": "Seq Scan",
          "Relation Name": "orders",
          Schema: "sales",
          Alias: "o",
          "Total Cost": 9,
          "Plan Rows": 20,
          Filter: "(total > 5)",
        },
      ],
    },
  },
];

const step = (type: string, more: Record<string, unknown> = {}) => ({
  "Node Type": type,
  "Plan Rows": 10,
  "Total Cost": 1,
  ...more,
});
const run = (rows: number, time: number, loops = 1) => ({
  "Actual Rows": rows,
  "Actual Total Time": time,
  "Actual Loops": loops,
});
const steps = (plan: unknown, ...rest: [((schema: string, table: string) => number | undefined)?]) =>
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
      step("Aggregate", {
        Strategy: "Hashed",
        Plans: [step("Hash Join", { "Join Type": "Left", Plans: [step("Nested Loop", { "Join Type": "Inner" })] })],
      }),
    ).map(({ title }) => title);
    expect(titles).toEqual(["Hashed Aggregate", "Hash Left Join", "Nested Loop"]);
  });

  it("separates the own time of a step, counting every run", () => {
    const [outer, inner] = steps(
      step("Nested Loop", { ...run(10, 50), Plans: [step("Index Scan", run(1, 0.2, 100))] }),
    );
    expect(outer?.actual).toMatchObject({ time: 50, ownTime: 30 });
    expect(inner?.actual).toMatchObject({ time: 20, ownTime: 20, loops: 100 });
  });

  it("warns if a whole table comes from another database", () => {
    const scan = (sql: string, more: Record<string, unknown> = {}) =>
      steps(
        step("Foreign Scan", {
          "Relation Name": "stock",
          Schema: "wh",
          "Plan Rows": 50_000,
          "Remote SQL": sql,
          ...more,
        }),
      )[0];
    const all = scan('SELECT item, " WHERE " FROM public.stock');
    expect(all?.title).toBe("Foreign Scan on wh.stock");
    expect(all?.details).toEqual(['Remote SQL: SELECT item, " WHERE " FROM public.stock']);
    expect(all?.warnings).toMatchObject([
      {
        kind: "foreign-scan",
        message: expect.stringContaining("Reads all of stock from another database, about 50,000 rows.") as string,
      },
    ]);
    expect(scan("SELECT item FROM public.stock", { Filter: "(f(item) > 5)" })?.warnings[0]?.message).toContain(
      "applied here afterwards",
    );
    expect(scan("SELECT item FROM public.stock WHERE ((item = 5))")?.warnings).toEqual([]);
    expect(scan("SELECT item FROM public.stock LIMIT 5::bigint")?.warnings).toEqual([]);
    expect(scan("SELECT item FROM public.stock", { "Plan Rows": 100 })?.warnings).toEqual([]);
    const joined = scan("SELECT r1.a FROM (public.a r1 INNER JOIN public.b r2 ON (TRUE))", {
      "Relation Name": undefined,
      Relations: "(wh.a) INNER JOIN (wh.b)",
    });
    expect(joined).toMatchObject({ title: "Foreign Scan of (wh.a) INNER JOIN (wh.b)", warnings: [] });
    // Below LIMIT only a part is read.
    expect(
      steps(
        step("Limit", {
          Plans: [
            step("Foreign Scan", { "Relation Name": "stock", "Plan Rows": 50_000, "Remote SQL": "SELECT a FROM b" }),
          ],
        }),
      )[1]?.warnings,
    ).toEqual([]);
  });

  it("does not add up the time of parallel processes", () => {
    const [gather, scan] = steps(
      step("Gather", {
        ...run(30, 100),
        "Workers Launched": 2,
        "Workers Planned": 2,
        Plans: [step("Seq Scan", run(10, 90, 3))],
      }),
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

  const own = (plan: unknown) => steps(plan).map(({ actual }) => actual && Number(actual.ownTime?.toFixed(3)));
  const init = (name: string, time: number, more: Record<string, unknown> = {}) =>
    step("Aggregate", { ...run(1, time), "Parent Relationship": "InitPlan", "Subplan Name": name, ...more });

  it.each([
    ["before PostgreSQL 17", "InitPlan 1 (returns $0)", "(total > $0)"],
    ["since PostgreSQL 17", "InitPlan 1", "(total > (InitPlan 1).col1)"],
  ])("counts a subquery that runs once in the step that needs it, %s", (_, name, filter) => {
    const plan = step("Sort", {
      ...run(10, 110),
      // With VERBOSE, the steps above show the value as well.
      Output: [filter],
      Plans: [init(name, 80), step("Seq Scan", { ...run(10, 105), Filter: filter, Output: ["id"] })],
    });
    expect(own(plan)).toEqual([5, 80, 25]);
    expect(readPlan([{ Plan: plan }])?.approximate).toBe(false);
  });

  it("does not mistake $1 for $10", () => {
    const plan = step("Append", {
      ...run(10, 120),
      Plans: [
        init("InitPlan 1 (returns $1)", 80),
        step("Seq Scan", { ...run(5, 90), Filter: "(a = $1)" }),
        step("Seq Scan", { ...run(5, 90), Filter: "(a = $10)" }),
      ],
    });
    expect(readPlan([{ Plan: plan }])?.steps[2]?.actual?.ownTime).toBe(10);
  });

  it("counts it in Gather, which needs the value before the steps below", () => {
    const scan = step("Seq Scan", { ...run(10, 20, 3), Filter: "(total > $0)" });
    const gather = step("Gather", { ...run(30, 110), "Workers Launched": 2, Plans: [scan] });
    const plan = step("Sort", { ...run(30, 115), Plans: [init("InitPlan 1 (returns $0)", 80), gather] });
    expect(own(plan)).toEqual([5, 80, 10, 20]);
  });

  it("counts it in the condition that decides whether the steps below run", () => {
    const plan = step("Result", {
      ...run(10, 100),
      "One-Time Filter": "$0",
      Plans: [init("InitPlan 1 (returns $0)", 80), step("Seq Scan", { ...run(10, 15), Output: ["$0"] })],
    });
    expect(own(plan)).toEqual([5, 80, 15]);
  });

  it.each([
    ["no step shows it", {}, {}],
    ["steps beside each other need it", { Filter: "(a = $0)" }, { Filter: "(b = $0)" }],
  ])("says that times are approximate if %s", (_, left, right) => {
    const plan = step("Hash Join", {
      ...run(10, 200),
      Plans: [
        init("InitPlan 1 (returns $0)", 80),
        step("Seq Scan", { ...run(5, 90), ...left }),
        step("Seq Scan", { ...run(5, 90), ...right }),
      ],
    });
    const read = readPlan([{ Plan: plan }]);
    expect(read?.approximate).toBe(true);
    expect(read?.steps.every(({ actual }) => (actual?.ownTime ?? -1) >= 0)).toBe(true);
  });

  it("is sure of the times if a subquery never ran, or only one of the steps that need it did", () => {
    const never = step("Seq Scan", {
      ...run(10, 5),
      Plans: [init("InitPlan 1 (returns $0)", 0, { "Actual Loops": 0 })],
    });
    expect(readPlan([{ Plan: never }])?.approximate).toBe(false);
    const one = step("Append", {
      ...run(10, 100),
      Plans: [
        init("InitPlan 1 (returns $0)", 80),
        step("Seq Scan", { ...run(5, 95), Filter: "(a = $0)" }),
        step("Seq Scan", { ...run(0, 0, 0), Filter: "(b = $0)" }),
      ],
    });
    expect(own(one)).toEqual([5, 80, 15, 0]);
    expect(readPlan([{ Plan: one }])?.approximate).toBe(false);
  });

  it("says that times are approximate if several steps read a query in WITH", () => {
    const reader = step("CTE Scan", { ...run(10, 60), "CTE Name": "x" });
    const plan = step("Hash Join", {
      ...run(1, 130),
      Plans: [step("Seq Scan", { ...run(10, 50), "Subplan Name": "CTE x" }), reader, reader],
    });
    expect(readPlan([{ Plan: plan }])?.approximate).toBe(true);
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

  it.each([
    [
      "the inner side of a semi join",
      (scan: object) =>
        step("Nested Loop", { ...run(9, 9), "Join Type": "Semi", Plans: [step("Index Scan", run(9, 1)), scan] }),
    ],
    [
      "the inner side of an anti join",
      (scan: object) =>
        step("Nested Loop", {
          ...run(9, 9),
          "Join Type": "Anti",
          Plans: [step("Index Scan", run(9, 1)), step("Materialize", { ...run(9, 1), Plans: [scan] })],
        }),
    ],
    [
      "the inner side of a join with at most one match",
      (scan: object) =>
        step("Nested Loop", { ...run(9, 9), "Inner Unique": true, Plans: [step("Index Scan", run(9, 1)), scan] }),
    ],
    [
      "a semi join that merges",
      (scan: object) =>
        step("Merge Join", { ...run(9, 9), "Join Type": "Semi", Plans: [step("Index Scan", run(9, 1)), scan] }),
    ],
    [
      "EXISTS",
      (scan: object) =>
        step("Index Scan", {
          ...run(9, 9),
          Filter: "((id < 0) OR EXISTS(SubPlan 1))",
          Plans: [{ ...scan, "Subplan Name": "SubPlan 1" }],
        }),
    ],
    [
      "ANY",
      (scan: object) =>
        step("Index Scan", {
          ...run(9, 9),
          Filter: "(ANY (s.id = (SubPlan 1).col1))",
          Plans: [{ ...scan, "Subplan Name": "SubPlan 1" }],
        }),
    ],
    [
      "ALL",
      (scan: object) =>
        step("Index Scan", {
          ...run(9, 9),
          Filter: "(ALL (s.id > (SubPlan 1).col1))",
          Plans: [{ ...scan, "Subplan Name": "SubPlan 1" }],
        }),
    ],
    // Before PostgreSQL 17, and if it runs once, only its missing output shows what it is.
    [
      "EXISTS without its name",
      (scan: object) =>
        step("Index Scan", {
          ...run(9, 9),
          Output: ["id"],
          Filter: "(SubPlan 1)",
          Plans: [{ ...scan, "Subplan Name": "SubPlan 1" }],
        }),
    ],
    [
      "EXISTS that runs once",
      (scan: object) =>
        step("Result", {
          ...run(9, 9),
          Output: ["$0"],
          Plans: [{ ...scan, "Subplan Name": "InitPlan 1 (returns $0)" }],
        }),
    ],
  ])("expects %s to stop early", (_, around) => {
    const scan = step("Seq Scan", { "Relation Name": "events", Schema: "public", "Plan Rows": 2_000_000 });
    const warnings = (plan: unknown) => steps(plan, () => 2_000_000).flatMap((each) => each.warnings);
    expect(warnings(around(scan))).toEqual([]);
    expect(warnings(around({ ...scan, ...run(1, 1) }))).toEqual([]);
    // But not if it was measured to read a lot.
    const [warning] = warnings(around({ ...scan, ...run(1, 1), "Rows Removed by Filter": 400_000 }));
    expect(warning?.message).toMatch(/^Reads about 400,000 rows of events\./);
  });

  describe("a subquery that may read everything", () => {
    const plain = step("Seq Scan", { "Relation Name": "events", Schema: "public", Output: ["name"] });
    const scan = { ...plain, "Subplan Name": "SubPlan 1" };
    const messages = (subquery: object, output = "(SubPlan 1)") =>
      steps(step("Index Scan", { ...run(20, 9), Output: [output], Plans: [subquery] }), () => 2_000_000).flatMap(
        ({ warnings }) => warnings.map(({ message }) => message),
      );

    it("has a warning that is also true if it stops early", () => {
      expect(messages(scan)).toEqual([expect.stringMatching(/^May read all of events, about 2,000,000 rows\./)]);
      expect(messages({ ...scan, "Subplan Name": "InitPlan 1" }, "(InitPlan 1).col1")).toHaveLength(1);
    });

    it("says how often it was measured to read a lot", () => {
      expect(messages({ ...scan, ...run(1, 1, 20), "Rows Removed by Filter": 149_999 })).toEqual([
        expect.stringMatching(/^Reads about 150,000 rows of events in each of 20 runs\./),
      ]);
    });

    it("has no warning about returning few rows, which can be all that was asked for", () => {
      expect(messages({ ...scan, "Plan Rows": 5000, ...run(1, 1) })).toEqual([]);
    });

    it("reads everything for an array or below a sort, and not below a limit", () => {
      expect(messages(scan, "ARRAY(SubPlan 1)")).toEqual([expect.stringMatching(/^Reads all of events/)]);
      const above = (type: string) => step(type, { Output: ["name"], "Subplan Name": "SubPlan 1", Plans: [plain] });
      expect(messages(above("Sort"))).toEqual([expect.stringMatching(/^Reads all of events/)]);
      expect(messages(above("Limit"))).toEqual([]);
    });

    it("is not taken for EXISTS if its first step never shows its output", () => {
      expect(messages(step("Append", { "Subplan Name": "SubPlan 1", Plans: [plain] }))).toHaveLength(1);
    });
  });

  it("expects the outer side of a semi join, a join that hashes and a hashed subquery to read everything", () => {
    const scan = step("Seq Scan", { "Relation Name": "events", Schema: "public" });
    const kinds = (plan: unknown) =>
      steps(plan, () => 2_000_000).flatMap((each) => each.warnings.map(({ kind }) => kind));
    expect(kinds(step("Nested Loop", { "Join Type": "Semi", Plans: [scan, step("Index Scan")] }))).toEqual([
      "sequential-scan",
    ]);
    expect(kinds(step("Hash Join", { "Join Type": "Semi", Plans: [scan, step("Hash", { Plans: [scan] })] }))).toEqual([
      "sequential-scan",
      "sequential-scan",
    ]);
    const hashed = { ...scan, "Parent Relationship": "SubPlan", "Subplan Name": "SubPlan 1" };
    expect(kinds(step("Index Scan", { Filter: "(NOT (hashed SubPlan 1))", Plans: [hashed] }))).toEqual([
      "sequential-scan",
    ]);
  });

  it("judges a query in WITH by the steps that read it, not by the step that it is listed below", () => {
    const query = step("Seq Scan", { "Relation Name": "events", Schema: "public", "Subplan Name": "CTE x" });
    const read = step("CTE Scan", { "CTE Name": "x" });
    const messages = (plan: unknown) =>
      steps(plan, () => 2_000_000).flatMap(({ warnings }) => warnings.map(({ message }) => message));
    const all = [expect.stringMatching(/^Reads all of events/)];
    expect(messages(step("Limit", { Plans: [query, step("Sort", { Plans: [read] })] }))).toEqual(all);
    expect(
      messages(step("Merge Join", { Plans: [query, step("Sort", { Plans: [read] }), step("Index Scan")] })),
    ).toEqual(all);
    expect(messages(step("Limit", { Plans: [query, read] }))).toEqual([]);
    expect(messages(step("Aggregate", { Plans: [query, step("Limit", { Plans: [read] })] }))).toEqual([]);
    // One query in WITH reads the other.
    const second = step("Aggregate", { "Subplan Name": "CTE y", Plans: [read] });
    expect(messages(step("Limit", { Plans: [query, second, step("CTE Scan", { "CTE Name": "y" })] }))).toEqual(all);
    expect(messages(step("Limit", { Plans: [query] }))).toEqual([expect.stringMatching(/^May read all of events/)]);
  });

  it("trusts what was measured more than an outdated estimate", () => {
    const scan = step("Seq Scan", { "Relation Name": "events", Schema: "public", ...run(10, 5) });
    expect(steps(scan, () => 2_000_000)[0]?.warnings).toEqual([]);
  });

  it("knows the size of a table only with its schema", () => {
    const rows = vi.fn((schema: string) => (schema === "archive" ? 2_000_000 : 10));
    const scan = step("Seq Scan", { "Relation Name": "events" });
    expect(steps(scan, rows)[0]?.warnings).toEqual([]);
    expect(rows).not.toHaveBeenCalled();
    expect(steps({ ...scan, Schema: "archive" }, rows)[0]?.warnings).toHaveLength(1);
    expect(rows).toHaveBeenCalledWith("archive", "events");
  });

  it("reports a wrong estimate only where it starts", () => {
    const found = steps(step("Sort", { ...run(5000, 2), Plans: [step("Index Scan", run(5000, 1))] }));
    expect(found.map(({ warnings }) => warnings.length)).toEqual([0, 1]);
  });

  it("warns about reading all of a large table", () => {
    const scan = step("Seq Scan", { "Relation Name": "events", Schema: "public", Filter: "(kind = 1)" });
    expect(steps(scan)[0]?.warnings).toEqual([]);
    expect(steps(scan, () => 2_000_000)[0]?.warnings[0]?.message).toMatch(
      /Reads all of events, about 2,000,000 rows.*index/,
    );
    const measured = step("Seq Scan", { "Relation Name": "events", ...run(10, 5), "Rows Removed by Filter": 300_000 });
    expect(steps(measured)[0]?.warnings[0]?.message).toContain("about 300,000 rows");
  });

  it("does not warn about a scan that a limit stops, or add up equal scans of parallel processes", () => {
    const scan = step("Seq Scan", { "Relation Name": "events", Schema: "public" });
    expect(steps(step("Limit", { Plans: [scan] }), () => 2_000_000)[1]?.warnings).toEqual([]);
    const each = step("Seq Scan", {
      "Relation Name": "small",
      ...run(50_000, 1, 3),
      "Plan Rows": 50_000,
      "Parallel Aware": false,
    });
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
    expect(screen.getAllByRole("columnheader").map(({ textContent }) => textContent)).toEqual([
      "Step",
      "Estimated rows",
      "Cost",
    ]);
  });

  it("says that ANALYZE ran the query, and compares the rows", () => {
    const { container } = render(
      <PlanView plan={[{ Plan: step("Index Scan", run(5000, 12.345)), "Execution Time": 13, "Planning Time": 0.5 }]} />,
    );
    expect(container.textContent).toContain(
      "Measured with ANALYZE, which ran the query. It took 13 ms, and 0.5 ms to plan.",
    );
    const cells = within(screen.getByRole("row", { name: /Index Scan/ })).getAllByRole("cell");
    expect(cells.map(({ textContent }) => textContent)).toEqual(["12 ms", "12 ms", "5,000", "10", "1"]);
  });

  it("shows small costs with their fraction", () => {
    render(<PlanView plan={[{ Plan: step("Result", { "Total Cost": 0.26 }) }]} />);
    expect(screen.getByRole("row", { name: /Result/ }).textContent).toMatch(/0\.26$/);
  });

  it("says when the own times are approximate", () => {
    const subquery = step("Result", { ...run(1, 5), "Subplan Name": "InitPlan 1 (returns $0)" });
    const { container } = render(<PlanView plan={[{ Plan: step("Limit", { ...run(1, 9), Plans: [subquery] }) }]} />);
    expect(container.textContent).toContain("Own times are approximate");
  });

  it("shows a message instead of something else than a plan", () => {
    render(<PlanView plan={{ rows: 1 }} />);
    expect(screen.getByRole("alert").textContent).toContain("The plan cannot be shown");
  });
});
