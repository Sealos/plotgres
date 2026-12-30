import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { Chart } from "./Chart";
import { type ChartSpec, prepareChart } from "./model";
import { PartContext } from "./part";
import { layoutSunburst, onCircle, outlineOf } from "./sunburstLayout";
import type { TreeChart } from "./treeModel";

const names = ["continent", "country", "channel", "device", "visits"];
const rows: Value[][] = [
  ["Europe", "Germany", "Search", "Phone", "40"],
  ["Europe", "Germany", "Mail", "Phone", "10"],
  ["Europe", "Italy", "Search", "Computer", "10"],
  ["Asia", "India", "Search", "Phone", "30"],
  ["Asia", null, "Mail", "Phone", "10"],
];
const visits = resultFromColumns(
  names.map((name) => ({ name, type: name === "visits" ? "integer" : "text" })),
  names.map((_, column) => rows.map((row) => row[column] ?? null)),
);
const spec: ChartSpec = {
  type: "sunburst",
  x: "continent",
  group: "country",
  levels: ["channel", "device"],
  series: [{ column: "visits" }],
};

function treeOf(chosen = spec): TreeChart {
  const prepared = prepareChart(visits, chosen);
  if (prepared.state !== "ready" || prepared.chart.type !== "sunburst") {
    throw new Error(prepared.state);
  }
  return prepared.chart;
}

describe("the rings of a sunburst", () => {
  it("have the angles of their values, and every part is over the one that it is in", () => {
    const { arcs, diameter } = layoutSunburst(treeOf(), 600, 300);
    const of = (path: string) => arcs.find((arc) => arc.path.join(".") === path);
    expect([of("0")?.from, of("0")?.to, of("1")?.to]).toEqual([0, 0.6, 1]);
    expect([of("0.0")?.to, of("0.1")?.from, of("0.1")?.to]).toEqual([0.5, 0.5, 0.6]);
    expect(of("0.0.1.0")?.from).toBeCloseTo(0.4);
    expect(of("1.1")?.part.label).toBe("NULL");
    expect(of("0.0.0.0")?.outer).toBeCloseTo(diameter / 2);
    for (const { inner, outer, path } of arcs) {
      expect(inner).toBeCloseTo(
        path.length === 1 ? (diameter / 2) * 0.3 : (of(path.slice(0, -1).join("."))?.outer ?? 0),
      );
      expect(outer).toBeGreaterThan(inner);
    }
  });

  it("have a name only where all of it is inside of its arc", () => {
    const { arcs } = layoutSunburst(treeOf(), 900, 420);
    expect(arcs.filter(({ name }) => name !== undefined).length).toBeGreaterThan(4);
    for (const { name, part, inner, outer, from, to } of arcs) {
      if (name !== undefined) {
        expect(Math.abs(name.turned)).toBeLessThanOrEqual(90); // Never upside down.
        const half = (part.label.length * 6) / 2;
        for (const side of [-half, half]) {
          const angle = (name.turned * Math.PI) / 180;
          const [x, y] = [name.x + side * Math.cos(angle), name.y + side * Math.sin(angle)];
          const radius = Math.hypot(x, y);
          const share = (Math.atan2(y, x) / (2 * Math.PI) + 1.25) % 1;
          expect(radius > inner && radius < outer && share > from && share < to).toBe(true);
        }
      }
    }
  });

  it("stand beside their legend in a wide card, above it in a narrow one, and alone in a small one", () => {
    const seen = (width: number, height: number) => {
      const { diameter, legend } = layoutSunburst(treeOf(), width, height);
      return [diameter <= Math.min(width, height), legend.isBeside, legend.rows];
    };
    expect(seen(600, 300)).toEqual([true, true, 3]);
    expect(seen(300, 320)).toEqual([true, false, 3]);
    expect(seen(200, 160)).toEqual([true, false, 0]);
    expect(seen(130, 120)).toEqual([true, false, 0]);
    expect(layoutSunburst(treeOf(), 0, 0).diameter).toBe(0);
  });

  it("are drawn whole if there is only one part", () => {
    const ring = { inner: 10, outer: 20, from: 0, to: 1 };
    expect(outlineOf(ring).match(/A/g)).toHaveLength(4);
    expect(outlineOf(ring).match(/M/g)).toHaveLength(2);
    // One that is nearly whole ends where it begins, after rounding. Each half of it still ends somewhere else.
    const [start = "", ...ends] = outlineOf({ ...ring, to: 0.9999999 })
      .split(/[MALZ]/)
      .filter((part) => part !== "")
      .map((part) => part.split(" ").slice(-2).join(" ").replace("-0.00", "0.00"));
    expect([start, ...ends]).toEqual([
      "0.00 -20.00",
      "0.00 20.00",
      "0.00 -20.00",
      "0.00 -10.00",
      "0.00 10.00",
      "0.00 -10.00",
    ]);
    const { x, y } = onCircle(10, 0.25);
    expect([Math.round(x), Math.round(y)]).toEqual([10, 0]);
  });
});

describe("a sunburst", () => {
  beforeEach(() => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(700);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(300);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("needs two rings, and its columns", () => {
    const one: ChartSpec = { type: "sunburst", x: "continent", levels: ["channel"], series: [{ column: "visits" }] };
    expect(prepareChart(visits, one)).toMatchObject({
      state: "incompatible",
      reason: "Choose a column for the second ring too. With a single ring, a pie shows the same.",
    });
    expect(prepareChart(visits, { ...spec, levels: ["gone"] })).toMatchObject({
      state: "incompatible",
      reason: 'The result has no column named "gone". Choose another one.',
    });
  });

  it("goes in and out of its rings with the keyboard, and hands over the rows of a part", async () => {
    const choose = vi.fn();
    render(
      <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
        <Chart result={visits} spec={spec} label="Visits" />
      </PartContext>,
    );
    const parts = await screen.findByRole("application");
    const press = (key: string) => {
      fireEvent.keyDown(parts, { key });
      return screen.getByRole("status").textContent;
    };
    expect(press("End")).toBe("Asia: 40, 40% of the total");
    expect(press("ArrowDown")).toBe("Asia, India: 30, 30% of the total, 75% of Asia");
    press("ArrowDown");
    expect(press("ArrowDown")).toBe("Asia, India, Search, Phone: 30, 30% of the total, 100% of Search");
    expect(press("ArrowDown")).toBe("Asia, India, Search, Phone: 30, 30% of the total, 100% of Search");
    fireEvent.keyDown(parts, { key: "Enter" });
    expect(choose).toHaveBeenCalledWith(
      expect.objectContaining({ rows: [3], places: [0, 1, 2, 3] }),
      expect.anything(),
    );
    fireEvent.click(screen.getByText("60%")); // In the legend.
    expect(choose).toHaveBeenLastCalledWith(
      expect.objectContaining({ rows: [0, 1, 2], places: [0], label: "Europe" }),
      expect.anything(),
    );
  });

  it("keeps the only row of its legend for a total that is too long for the middle", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(700);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(40);
    const long: ChartSpec = { ...spec, format: { suffix: " visits of people from everywhere" } };
    const { total, legend } = layoutSunburst(treeOf(long), 700, 40);
    expect([total, legend.rows]).toEqual([undefined, 1]);
    const { container } = render(<Chart result={visits} spec={long} label="Visits" />);
    await screen.findByRole("application");
    expect(container.textContent).toContain("Total");
    expect(container.textContent).not.toContain("more");
  });
});
