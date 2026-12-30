import type { EChartsType } from "echarts/core";

import { type EventGroup, groupEvents, type PlacedEvent } from "./events";
import { markSize, type PlotArea } from "./EventLines";

/** Where the lines of events go on the canvas. */
export function linesOf(
  created: EChartsType,
  placed: readonly PlacedEvent[],
  width: number,
  height: number,
): { groups: readonly EventGroup[]; area: PlotArea } {
  const leftOf = (at: number) => created.convertToPixel({ xAxisIndex: 0 }, at);
  const found = placed.flatMap((each) => {
    // Between two categories, ECharts knows no place.
    const left = (leftOf(Math.floor(each.at)) + leftOf(Math.ceil(each.at))) / 2;
    return Number.isFinite(left) ? [{ left, placed: each }] : [];
  });
  return { groups: groupEvents(found, markSize), area: areaOf(created, width / 2, height) };
}

/** The top and the bottom of the axes. The middle of the canvas is always between them. */
function areaOf(created: EChartsType, x: number, height: number): PlotArea {
  const isInside = (y: number) => created.containPixel("grid", [x, y]);
  const edge = (outside: number) => {
    let [inner, outer] = [height / 2, outside];
    while (Math.abs(inner - outer) > 0.5) {
      const middle = (inner + outer) / 2;
      [inner, outer] = isInside(middle) ? [middle, outer] : [inner, middle];
    }
    return inner;
  };
  return { top: edge(0), bottom: edge(height) };
}
