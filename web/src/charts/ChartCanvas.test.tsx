import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import ChartCanvas from "./ChartCanvas";
import { prepareChart } from "./model";
import { PartContext } from "./part";

// Nothing has a size here, which is how each chart begins: it is drawn once the browser has measured its place.
it("can be used with the keyboard before it is drawn", () => {
  const result = resultFromColumns([{ name: "month", type: "date" }, { name: "sold", type: "integer" }], [["2026-05-01", "2026-06-01"], ["5", "7"]]);
  const prepared = prepareChart(result, { type: "line", x: "month", series: [{ column: "sold" }] });
  if (prepared.state !== "ready" || prepared.chart.type !== "line") {
    throw new Error("cannot be drawn");
  }
  const choose = vi.fn();
  const failed = vi.fn((event: Event) => { event.preventDefault(); });
  window.addEventListener("error", failed);
  render(
    <PartContext value={{ choose, action: "Go deeper", isChosen: false }}>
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
