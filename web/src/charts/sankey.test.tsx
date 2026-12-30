import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { resultFromColumns, type Value } from "../results/resultSet";
import { prepareChart } from "./model";
import { PartContext } from "./part";
import { groupsOf } from "./partValues";
import { fitsDrawing, Sankey } from "./Sankey";
import { mostFlows, mostNodes, type SankeyChart } from "./sankeyModel";

type Row = readonly [from: Value, to: Value, value: Value];
const resultOf = (rows: readonly Row[]) =>
  resultFromColumns(
    [
      { name: "page", type: "text" },
      { name: "next", type: "text" },
      { name: "visits", type: "numeric" },
    ],
    [0, 1, 2].map((column) => rows.map((row) => row[column] ?? null)),
  );
const prepare = (rows: readonly Row[], group: string | undefined = "next") =>
  prepareChart(resultOf(rows), {
    type: "sankey",
    x: "page",
    ...(group === "" ? {} : { group }),
    series: [{ column: "visits" }],
  });

function ready(rows: readonly Row[]): SankeyChart & { notes: readonly string[] } {
  const prepared = prepare(rows);
  if (prepared.state !== "ready" || prepared.chart.type !== "sankey") {
    throw new Error(`The diagram is ${prepared.state}`);
  }
  return { ...prepared.chart, notes: prepared.notes };
}

const shop: readonly Row[] = [
  ["Visit", "Basket", "1200"],
  ["Visit", "Leave", "1800"],
  ["Basket", "Order", "480"],
  ["Basket", "Leave", "720"],
];

it("needs both ends, and at least one flow", () => {
  expect(prepare(shop, "")).toMatchObject({
    state: "incompatible",
    reason: "Choose the columns that say where each row starts and where it ends.",
  });
  expect(
    prepare([
      ["A", "A", "1"],
      ["A", "B", "0"],
    ]),
  ).toMatchObject({ state: "incompatible" });
});

it("adds up the rows of a flow exactly, and says so", () => {
  const { flows, notes } = ready([
    ["A", "B", "0.1"],
    ["A", "B", "0.2"],
    ["A", "C", "1"],
  ]);
  expect(flows.map(({ text, part }) => [part.label, text, part.rows])).toEqual([
    ["A to C", "1", [2]],
    ["A to B", "0.3", [0, 1]],
  ]);
  expect(notes).toEqual(["1 flow adds up several rows."]);
});

it("draws at most so many names and flows, and says what is missing", () => {
  const chain = ready(
    Array.from({ length: 1000 }, (_, index): Row => [`Step ${String(index)}`, `Step ${String(index + 1)}`, "2"]),
  );
  expect(chain.nodes.length).toBeLessThanOrEqual(mostNodes);
  expect(chain.notes.join(" ")).toMatch(/^\d+ small flows are left out, [\d,]+ in total\./);
  const random = ready(
    Array.from({ length: 5000 }, (_, index): Row => [
      `N${String((index * 7919) % 211)}`,
      `N${String((index * 104_729) % 197)}`,
      String(1 + ((index * 31) % 997)),
    ]),
  );
  expect(random.nodes.length).toBeLessThanOrEqual(mostNodes);
  expect(random.flows.length).toBeLessThanOrEqual(mostFlows);
});

it("groups small names that only have flows in one direction", () => {
  const { nodes, flows, notes } = ready(
    Array.from({ length: 70 }, (_, index): Row => ["Shop", `Town ${String(index)}`, String(100 - index)]),
  );
  expect(nodes).toHaveLength(59);
  expect(nodes[0]).toMatchObject({ label: "Shop", text: String((100 + 31) * 35) });
  const other = nodes.findIndex(({ label }) => label === "Other (13)");
  expect(nodes[other]).toMatchObject({ color: "other", part: { places: [1] } });
  expect(flows.find(({ to }) => to === other)?.part.rows).toHaveLength(13);
  expect(notes).toEqual(['13 small names are grouped as "Other".']);
});

it("hands out the rows of a name only if a filter gives exactly these", () => {
  const { nodes } = ready([...shop, ["Order", "Order", "3"]]);
  const rows = Object.fromEntries(nodes.map(({ label, part }) => [label, part?.rows]));
  // Baskets have flows in both directions, and orders a row that is not drawn.
  expect(rows).toEqual({ Visit: [0, 1], Leave: [1, 3], Basket: undefined, Order: undefined });
  const visit = nodes.find(({ label }) => label === "Visit")?.part;
  expect(visit && groupsOf(visit, [0, 1])).toEqual([
    { column: 0, values: ["Visit"] },
    { column: 1, values: ["Basket", "Leave"] },
  ]);
});

it("draws the largest flows if every flow touches a small name in the middle", () => {
  const { nodes, flows, notes } = ready(
    Array.from({ length: 180 }, (_, index) => index).flatMap((index): Row[] => {
      const [end, middle] = [String(Math.floor(index / 3)), `m${String(index)}`];
      return [
        [`a${end}`, middle, "1"],
        [middle, `b${end}`, "1"],
      ];
    }),
  );
  expect(nodes.length).toBeLessThanOrEqual(mostNodes);
  expect(flows.length).toBeGreaterThan(20);
  expect(notes).toEqual([expect.stringContaining("small flows are left out")]);
});

it("counts the rows that add nothing to the rows of their flow", () => {
  const { flows, nodes } = ready([
    ["A", "B", "1"],
    ["A", "B", "2"],
    ["A", "B", "0"],
    ["A", "B", null],
  ]);
  const [flow] = flows;
  expect(flow).toMatchObject({ text: "3", part: { rows: [0, 1, 2, 3] } });
  expect(flow && groupsOf(flow.part, [0, 1])).toEqual([
    { column: 0, values: ["A"] },
    { column: 1, values: ["B"] },
  ]);
  expect(nodes[0]?.part?.rows).toEqual([0, 1, 2, 3]);
});

it("takes very many rows", () => {
  expect(ready(Array.from({ length: 200_000 }, (): Row => ["A", "B", "1"])).flows[0]?.text).toBe("200000");
  expect(ready(Array.from({ length: 200_000 }, (_, index): Row => [`A${String(index)}`, "B", "1"])).nodes).toHaveLength(
    59,
  );
}, 60_000);

it("fits as long as the names between the layers have room", () => {
  expect(fitsDrawing(2, { width: 340, height: 300 })).toBe(true);
  expect(fitsDrawing(5, { width: 340, height: 300 })).toBe(false);
  expect(fitsDrawing(5, { width: 800, height: 300 })).toBe(true);
  expect(fitsDrawing(5, { width: 800, height: 100 })).toBe(false);
});

const sized = (width: number, height: number) => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(width);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(height);
};
afterEach(() => {
  vi.restoreAllMocks();
});

it("can be read and pressed with the keyboard", () => {
  sized(800, 400);
  const choose = vi.fn();
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <Sankey chart={ready(shop)} />
    </PartContext>,
  );
  expect(
    screen.getByRole("img", { name: "Sankey diagram of visits, from page to next, with 4 names and 4 flows." }),
  ).toBeDefined();
  const diagram = screen.getByRole("application");
  const says = (key: string, text: string) => {
    fireEvent.keyDown(diagram, { key });
    expect(screen.getByRole("status").textContent).toContain(text);
  };
  says("ArrowDown", "Visit: 3,000, 0 flows in, 2 flows out");
  says("ArrowRight", "Visit to Leave: 1,800, 60% of Visit");
  says("ArrowDown", "Visit to Basket: 1,200, 40% of Visit");
  fireEvent.keyDown(diagram, { key: "Enter" });
  expect(choose).toHaveBeenCalledWith(
    expect.objectContaining({ rows: [0], places: [0, 1], label: "Visit to Basket" }),
    expect.anything(),
  );
  says("ArrowRight", "Basket: 1,200, 1 flow in, 2 flows out");
  // Its rows cannot be told by one filter.
  fireEvent.keyDown(diagram, { key: "Enter" });
  expect(choose).toHaveBeenCalledOnce();
  says("ArrowLeft", "Visit to Basket");
  says("End", "Order");
  says("Home", "Visit");
});

it("is a list where there is no room, with one stop of the Tab key", () => {
  sized(200, 400);
  const choose = vi.fn();
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <Sankey chart={ready(shop)} />
    </PartContext>,
  );
  const buttons = screen.getAllByRole("button");
  expect(buttons.map((button) => button.tabIndex)).toEqual([0, -1, -1, -1]);
  expect(buttons[0]?.getAttribute("aria-label")).toBe("Visit to Leave: 1,800, 60% of Visit. Drill down");
  buttons[0]?.focus();
  fireEvent.keyDown(buttons[0] ?? document.body, { key: "ArrowDown" });
  expect(document.activeElement).toBe(buttons[1]);
  fireEvent.click(buttons[1] ?? document.body);
  expect(choose).toHaveBeenCalledWith(expect.objectContaining({ label: "Visit to Basket" }), expect.anything());
});

it("writes names as text", () => {
  sized(800, 400);
  const { container } = render(<Sankey chart={ready([["<img src=x>", "<b>B</b>", "1"]])} />);
  expect(screen.getByText("<b>B</b>")).toBeDefined();
  expect(container.querySelector("img, b")).toBeNull();
});

it("has its tooltip above the pointer in the lower half of what can be seen", () => {
  sized(800, 200);
  const flows = Array.from({ length: 40 }, (_, index): [string, string, string] => [
    `From ${String(index)}`,
    `To ${String(index)}`,
    "1",
  ]);
  const { container } = render(<Sankey chart={ready(flows)} />);
  const node = container.querySelector("[data-active] path, svg path");
  const isLow = (clientY: number) => {
    fireEvent.pointerMove(node ?? container, { clientX: 10, clientY });
    return container.querySelector("strong")?.parentElement?.hasAttribute("data-low");
  };
  expect(parseFloat(container.querySelector("svg")?.getAttribute("height") ?? "")).toBeGreaterThan(400);
  expect([isLow(20), isLow(180)]).toEqual([false, true]);
});
