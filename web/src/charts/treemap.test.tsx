import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { type ResultSet, resultFromColumns, type Value } from "../results/resultSet";
import { Chart } from "./Chart";
import { type ChartSpec, prepareChart } from "./model";
import { PaperContext } from "./paper";
import { PartContext } from "./part";
import { groupsOf } from "./partValues";
import cases from "./squarifyCases.json";
import { nextPath, type TreeChart } from "./treeModel";
import { layoutTreemap, squarify, wrapped } from "./treemapLayout";

const resultOf = (rows: readonly (readonly Value[])[], names = ["region", "product", "sales"]): ResultSet =>
  resultFromColumns(
    names.map((name) => ({ name, type: name === "sales" ? "numeric" : "text" })),
    names.map((_, column) => rows.map((row) => row[column] ?? null)),
  );
const nested: ChartSpec = { type: "treemap", x: "region", group: "product", series: [{ column: "sales" }] };

function treeOf(result: ResultSet, spec = nested): TreeChart {
  const prepared = prepareChart(result, spec);
  if (prepared.state !== "ready" || prepared.chart.type !== "treemap") {
    throw new Error(prepared.state);
  }
  return prepared.chart;
}

const sales = resultOf([
  ["North", "Shoes", "50"],
  ["North", "Hats", "20"],
  ["South", "Shoes", "25"],
  ["South", "Hats", "5"],
  ["South", "Bags", null],
]);

describe("the areas of a treemap", () => {
  it.each(cases)("are divided as in an email: $name", ({ sizes, box, boxes }) => {
    const [left = 0, top = 0, width = 0, height = 0] = box;
    const divided = squarify(sizes, { left, top, width, height }).map((each) => [
      each.left,
      each.top,
      each.width,
      each.height,
    ]);
    expect(divided).toHaveLength(boxes.length);
    for (const [index, each] of divided.entries()) {
      for (const [side, value] of each.entries()) {
        expect(value).toBeCloseTo(boxes[index]?.[side] ?? Number.NaN, 6);
      }
    }
  });

  it("stay within the drawing, do not overlap, and are two pixels apart", () => {
    const rows = Array.from({ length: 200 }, (_, row): Value[] => [
      `R ${String(row % 7)}`,
      `P ${String(row)}`,
      String((row * 37) % 101),
    ]);
    for (const [width, height] of [
      [1200, 500],
      [340, 260],
      [150, 90],
    ] as const) {
      const drawn = layoutTreemap(treeOf(resultOf(rows)), width, height).map(({ box }) => box);
      for (const [index, a] of drawn.entries()) {
        expect(a.left >= 0 && a.top >= 0 && a.left + a.width <= width + 1 && a.top + a.height <= height + 1).toBe(true);
        for (const b of drawn.slice(index + 1)) {
          if (Math.min(a.width, a.height, b.width, b.height) > 1) {
            expect(
              a.left + a.width + 2 <= b.left ||
                b.left + b.width + 2 <= a.left ||
                a.top + a.height + 2 <= b.top ||
                b.top + b.height + 2 <= a.top,
            ).toBe(true);
          }
        }
      }
    }
  });

  it("stay inside when they are smaller than the gap", () => {
    for (const [width, height] of [
      [400, 200],
      [200, 400],
    ] as const) {
      const rows: Value[][] = [
        ["Large", "", "999"],
        ["Small", "", "1"],
      ];
      const [, small] = layoutTreemap(
        treeOf(resultOf(rows), { type: "treemap", x: "region", series: [{ column: "sales" }] }),
        width,
        height,
      );
      expect(small?.box).toMatchObject(
        width > height ? { left: 399, width: 1, height: 200 } : { top: 399, width: 200, height: 1 },
      );
    }
  });

  it("say when a heading is cut", () => {
    const rows: Value[][] = [
      ["Everything for the garden and the balcony", "Pots", "1"],
      ["Toys", "Bricks", "1"],
    ];
    const headings = layoutTreemap(treeOf(resultOf(rows)), 240, 200).filter(({ isHeading }) => isHeading);
    expect(headings.map(({ isNamed }) => isNamed)).toEqual([false, true]);
  });

  it("lose their values first, and then their names", () => {
    const seen = (width: number, height: number, chart = treeOf(sales)) => {
      const drawn = layoutTreemap(chart, width, height);
      return [
        drawn.filter(({ isHeading }) => isHeading).length,
        drawn.filter(({ isHeading, lines }) => !isHeading && lines.length > 0).length,
        drawn.filter(({ isHeading, hasValue }) => !isHeading && hasValue).length,
      ];
    };
    expect(seen(800, 400)).toEqual([2, 4, 4]);
    expect(seen(200, 100, treeOf(sales, { ...nested, format: { suffix: " pieces of clothing" } }))).toEqual([2, 3, 0]);
    expect(seen(100, 60)).toEqual([1, 1, 0]);
    expect(seen(50, 30)).toEqual([0, 0, 0]);
  });

  it("have whole names or none", () => {
    expect(wrapped("Shoes and boots", 60, 3)).toEqual(["Shoes", "and boots"]);
    expect(wrapped("Shoes and boots", 60, 1)).toEqual([]);
    expect(wrapped("Incomprehensibilities", 60, 3)).toEqual([]);
  });
});

describe("a treemap", () => {
  it("has parts that say which rows they stand for", () => {
    const { parts } = treeOf(sales);
    const [north, south] = parts;
    expect(groupsOf(north?.part ?? { result: sales, rows: [], places: [] }, [0, 1])).toEqual([
      { column: 0, values: ["North"] },
      { column: 1, values: ["Shoes", "Hats"] },
    ]);
    // The bags have no area, and still belong to the south.
    expect(south?.part.rows).toEqual([2, 3, 4]);
    expect(south?.children.map(({ label }) => label)).toEqual(["Shoes", "Hats"]);
  });

  it("puts what is too small into a part that has all of its rows", () => {
    const rows = Array.from({ length: 40 }, (_, row): Value[] => [`City ${String(row + 1)}`, "", String(100 - row)]);
    const { parts } = treeOf(resultOf(rows), { ...nested, group: undefined } as unknown as ChartSpec);
    const other = parts.at(-1);
    expect([parts.length, other?.label, other?.part.rows.length]).toEqual([30, "Other (11)", 11]);
    expect(groupsOf(other?.part ?? { result: sales, rows: [], places: [] }, [0])).toEqual([
      { column: 0, values: rows.slice(29).map(([name]) => name) },
    ]);
  });

  it("shows the largest parts even if all of them are small", () => {
    const rows = Array.from({ length: 600 }, (_, row): Value[] => [`Customer ${String(row)}`, "", "1"]);
    const { parts } = treeOf(resultOf(rows), { type: "treemap", x: "region", series: [{ column: "sales" }] });
    expect(parts.map(({ label }) => label).slice(6)).toEqual(["Customer 6", "Other (593)"]);
  });

  it("never puts a single part into the others", () => {
    const rows = [["Large", "", "10000"], ...Array.from({ length: 7 }, (_, row) => [`Small ${String(row)}`, "", "1"])];
    const { parts } = treeOf(resultOf(rows), { type: "treemap", x: "region", series: [{ column: "sales" }] });
    expect(parts.map(({ label }) => label).at(-1)).toBe("Small 6");
  });

  it("waits for all rows, and warns if some are missing", () => {
    expect(prepareChart({ ...sales, partial: true }, nested).state).toBe("waiting");
    expect(prepareChart({ ...sales, truncated: true }, nested)).toMatchObject({
      notes: [
        "1 row is not shown because it has no value.",
        "Rows are missing, so the sums and shares are incomplete.",
      ],
    });
    expect(
      prepareChart(
        resultOf([
          ["North", "Hats", "-1"],
          ["North", "Bags", "0"],
        ]),
        nested,
      ),
    ).toMatchObject({
      state: "incompatible",
      reason: "There is nothing to draw, because no row has a value above zero: 1 is zero and 1 is negative.",
    });
  });

  it("does not add up percents of cohorts", () => {
    const names = ["cohort", "people_in_cohort", "periods_later", "people", "percent", "is_over"];
    const result = resultFromColumns(
      names.map((name) => ({ name, type: name === "cohort" ? "date" : name === "is_over" ? "boolean" : "integer" })),
      [["2026-01-01"], ["5"], ["0"], ["5"], ["100"], ["t"]],
    );
    expect(
      prepareChart(result, { type: "treemap", x: "periods_later", group: "cohort", series: [{ column: "percent" }] })
        .state,
    ).toBe("incompatible");
  });

  it("is quick with many rows", () => {
    const rows = Array.from({ length: 10_000 }, (_, row): Value[] => [
      `R ${String(row % 40)}`,
      `P ${String(row % 900)}`,
      `${String(row)}.25`,
    ]);
    const result = resultOf(rows);
    const start = performance.now();
    layoutTreemap(treeOf(result), 1000, 500);
    expect(performance.now() - start).toBeLessThan(5000);
  });
});

describe("a treemap on the page", () => {
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(600);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(300);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("goes between siblings and levels with the arrow keys, and says where it is", async () => {
    const choose = vi.fn();
    render(
      <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
        <Chart result={sales} spec={nested} label="Sales" />
      </PartContext>,
    );
    const parts = await screen.findByRole("application");
    expect(
      screen.getByRole("img", {
        name: /^Treemap of sales by region and product, 100 in total: North 70 \(70%\), South 30 \(30%\)\.$/,
      }),
    ).toBeDefined();
    const press = (key: string) => {
      fireEvent.keyDown(parts, { key });
      return screen.getByRole("status").textContent;
    };
    expect(press("ArrowRight")).toBe("North: 70, 70% of the total");
    expect(press("ArrowDown")).toBe("North, Shoes: 50, 50% of the total, 71.4% of North");
    expect(press("ArrowRight")).toBe("North, Hats: 20, 20% of the total, 28.6% of North");
    expect(press("ArrowRight")).toBe("North, Hats: 20, 20% of the total, 28.6% of North");
    fireEvent.keyDown(parts, { key: "Enter" });
    expect(choose).toHaveBeenCalledWith(
      expect.objectContaining({ rows: [1], label: "North, Hats" }),
      expect.anything(),
    );
    expect(press("ArrowUp")).toBe("North: 70, 70% of the total");
    expect(press("End")).toBe("South: 30, 30% of the total");
  });

  it("lists a name on paper that is cut in its heading", async () => {
    const garden =
      "Everything for the garden, the balcony, the terrace, the greenhouse and the small shed behind the house";
    const rows: Value[][] = [
      [garden, "Pots", "1"],
      ["Toys", "Bricks", "1"],
    ];
    render(
      <PaperContext value={{ kind: "paper", height: 300, rows: 10 }}>
        <Chart result={resultOf(rows)} spec={nested} label="Sales" />
      </PaperContext>,
    );
    expect((await screen.findByText(/^Too small for a name/)).textContent).toBe(`Too small for a name: ${garden} 1.`);
  });

  it("hands over the part that was pressed, and names it as text", async () => {
    const choose = vi.fn();
    const result = resultOf([
      ["<b>North</b>", "Shoes", "5"],
      ["South", "Shoes", "4"],
    ]);
    render(
      <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
        <Chart result={result} spec={nested} label="Sales" />
      </PartContext>,
    );
    fireEvent.click(await screen.findByText("<b>North</b>"));
    expect(choose).toHaveBeenCalledWith(
      expect.objectContaining({ rows: [0], label: "<b>North</b>" }),
      expect.anything(),
    );
  });

  it("shows what a part is where a press leads nowhere", async () => {
    render(<Chart result={sales} spec={nested} label="Sales" />);
    fireEvent.click(await screen.findByText("North"));
    expect(await screen.findByText("70% of the total")).toBeDefined();
    fireEvent.scroll(document);
    expect(screen.queryByText("70% of the total")).toBeNull();
  });
});

it("finds the first and the last part when nothing is reached yet", () => {
  const chart = treeOf(sales);
  expect(["ArrowRight", "ArrowDown", "End", "ArrowLeft"].map((key) => nextPath(chart, undefined, key))).toEqual([
    [0],
    [0],
    [1],
    [1],
  ]);
});
