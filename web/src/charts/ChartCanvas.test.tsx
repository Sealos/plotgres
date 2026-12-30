import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import ChartCanvas from "./ChartCanvas";
import { prepareChart } from "./model";
import { PartContext } from "./part";

// Nothing has a size here, which is how each chart begins: it is drawn once the browser has measured its place.
it("can be used with the keyboard before it is drawn", () => {
  const result = resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "sold", type: "integer" },
    ],
    [
      ["2026-05-01", "2026-06-01"],
      ["5", "7"],
    ],
  );
  const prepared = prepareChart(result, { type: "line", x: "month", series: [{ column: "sold" }] });
  if (prepared.state !== "ready" || prepared.chart.type !== "line") {
    throw new Error("cannot be drawn");
  }
  const choose = vi.fn();
  const failed = vi.fn((event: Event) => {
    event.preventDefault();
  });
  window.addEventListener("error", failed);
  render(
    <PartContext value={{ choose, action: "Drill down", isChosen: false }}>
      <ChartCanvas chart={prepared.chart} hidden={new Set()} averaged={new Set()} events={[]} />
    </PartContext>,
  );
  const parts = screen.getByRole("application");
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  fireEvent.keyDown(parts, { key: "Enter" });
  window.removeEventListener("error", failed);
  expect(failed.mock.calls.map(([event]) => (event as ErrorEvent).message)).toEqual([]);
  expect(choose).toHaveBeenCalledOnce();
});

it("tells its values to the keyboard also where a part leads nowhere", () => {
  const result = resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "sold", type: "integer" },
    ],
    [
      ["2026-05-01", "2026-06-02"],
      ["5", "7"],
    ],
  );
  const prepared = prepareChart(result, { type: "line", x: "month", series: [{ column: "sold" }] });
  if (prepared.state !== "ready" || prepared.chart.type !== "line") {
    throw new Error("cannot be drawn");
  }
  render(<ChartCanvas chart={prepared.chart} hidden={new Set()} averaged={new Set()} events={[]} />);
  const parts = screen.getByRole("application", { name: "Parts of the chart. The arrow keys go through them." });
  expect(parts.tabIndex).toBe(0);
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  expect(screen.getByRole("status").textContent).toBe("Jun 2, 2026: 7");
  // There is nothing to choose, so the key is left to the page.
  expect(fireEvent.keyDown(parts, { key: "Enter" })).toBe(true);
});

it("tells nothing of a series that the legend has switched off", () => {
  const result = resultFromColumns(
    [
      { name: "month", type: "date" },
      { name: "sold", type: "integer" },
      { name: "returned", type: "integer" },
    ],
    [
      ["2026-05-01", "2026-06-02"],
      ["5", "7"],
      ["1", "2"],
    ],
  );
  const prepared = prepareChart(result, {
    type: "line",
    x: "month",
    series: [{ column: "sold" }, { column: "returned" }],
  });
  if (prepared.state !== "ready" || prepared.chart.type !== "line") {
    throw new Error("cannot be drawn");
  }
  const { chart } = prepared;
  const canvas = (hidden: ReadonlySet<string>) => (
    <ChartCanvas chart={chart} hidden={hidden} averaged={new Set()} events={[]} />
  );
  const { rerender } = render(canvas(new Set()));
  const parts = screen.getByRole("application");
  const said = () => screen.getByRole("status").textContent;
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  expect(said()).toContain("sold: 5");
  rerender(canvas(new Set([chart.series[0]?.key ?? ""])));
  expect(said()).toBe("");
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  fireEvent.keyDown(parts, { key: "ArrowRight" });
  expect(said()).toContain("returned: 2");
});
