import { expect, it } from "vitest";

import { fileNameOf } from "./ChartPicture";

it("makes a name of a file from any title", () => {
  expect(["Orders by month", 'In/out: "a"  <b>?\n', "...", "", "x".repeat(200)].map(fileNameOf)).toEqual([
    "Orders by month.png",
    "In out a b.png",
    "Chart.png",
    "Chart.png",
    `${"x".repeat(100)}.png`,
  ]);
});
