import { describe, expect, it } from "vitest";

import type { NamedChartSpec } from "../questions/chartSpec";
import { suggestChart } from "../questions/visualization";
import { resultFromColumns, type Value } from "../results/resultSet";
import { decodePolyline, readPlace, readPosition } from "./geometry";
import { readMakers } from "./mapBackground";
import { type MapChart, mostPlaces } from "./mapModel";
import { prepareChart } from "./model";

const point = (longitude: number, latitude: number) =>
  JSON.stringify({ type: "Point", coordinates: [longitude, latitude] });

function result(columns: Record<string, readonly [type: string, values: readonly Value[]]>, truncated = false) {
  return resultFromColumns(
    Object.entries(columns).map(([name, [type]]) => ({ name, type })),
    Object.values(columns).map(([, values]) => values),
    truncated,
  );
}

function map(
  spec: Partial<NamedChartSpec>,
  columns: Parameters<typeof result>[0],
): { chart: MapChart; notes: readonly string[] } {
  const prepared = prepareChart(result(columns), {
    type: "map",
    x: "",
    series: [],
    format: { numbers: "plain" },
    ...spec,
  });
  if (prepared.state !== "ready" || prepared.chart.type !== "map") {
    throw new Error(JSON.stringify(prepared));
  }
  return { chart: prepared.chart, notes: prepared.notes };
}

describe("reading places", () => {
  it("puts the latitude first", () => {
    expect(readPlace(point(4.9, 52.37))).toMatchObject({ state: "place", shapes: { points: [[52.37, 4.9]] } });
    expect(readPosition("52.37", "4.9")).toMatchObject({ state: "place", shapes: { points: [[52.37, 4.9]] } });
  });

  it("reads every shape, also inside of others", () => {
    const read = readPlace(
      JSON.stringify({
        type: "FeatureCollection",
        features: [
          {
            type: "Feature",
            properties: {},
            geometry: {
              type: "MultiLineString",
              coordinates: [
                [
                  [0, 0],
                  [1, 1],
                ],
                [
                  [2, 2],
                  [3, 3],
                ],
              ],
            },
          },
          {
            type: "Feature",
            properties: {},
            geometry: {
              type: "GeometryCollection",
              geometries: [
                {
                  type: "Polygon",
                  coordinates: [
                    [
                      [0, 0],
                      [4, 0],
                      [4, 4],
                      [0, 0],
                    ],
                    [
                      [1, 1],
                      [2, 1],
                      [2, 2],
                      [1, 1],
                    ],
                  ],
                },
                { type: "MultiPoint", coordinates: [[5, 6]] },
              ],
            },
          },
          { type: "Feature", properties: {}, geometry: null },
        ],
      }),
    );
    expect(read).toMatchObject({
      state: "place",
      positions: 13,
      shapes: { points: [[6, 5]], lines: [{ length: 2 }, { length: 2 }], areas: [[{ length: 4 }, { length: 4 }]] },
    });
  });

  it.each([
    [point(200_000, 400_000), "outside"],
    [point(4, 91), "outside"],
    ['{"type":"Point","coordinates":[]}', "empty"],
    ['{"type":"Point","coordinates":[NaN,NaN]}', "unknown"],
    ['{"type":"Point","coordinates":["1","2"]}', "unknown"],
    ['{"type":"Shop"}', "unknown"],
    ["{", "unknown"],
    ["Rome", "unknown"],
    ["", "unknown"],
    ['{"type":"LineString","coordinates":null}', "unknown"],
  ])("says what is wrong with %s", (value, state) => {
    expect(readPlace(value).state).toBe(state);
  });

  it("reads encoded polylines", () => {
    // The example of the description of the format.
    expect(decodePolyline("_p~iF~ps|U_ulLnnqC_mqNvxq`@")).toEqual([
      [38.5, -120.2],
      [40.7, -120.95],
      [43.252, -126.453],
    ]);
    expect(readPlace("_p~iF~ps|U_ulLnnqC_mqNvxq`@")).toMatchObject({
      state: "place",
      shapes: { lines: [{ length: 3 }] },
    });
    expect(decodePolyline("_p~iF~ps|U_")).toBeUndefined();
    expect(readPlace("{os~H_`|\\SS")).toMatchObject({
      state: "place",
      shapes: {
        lines: [
          [
            [52.37006, 4.9],
            [52.37016, 4.9001],
          ],
        ],
      },
    });
  });
});

describe("a map", () => {
  it("counts what it leaves out, and says why", () => {
    const { chart, notes } = map(
      { x: "place" },
      {
        place: [
          "geometry",
          [
            point(1, 1),
            null,
            '{"type":"Point","coordinates":[]}',
            "0101000000000000000000F03F0000000000000040",
            "0101000020E6100000000000000000F03F0000000000000040",
            point(1, 100),
            '{"points":900,"type":"LineString","coordinates":[[0,0],[1,1]]}',
          ],
        ],
      },
    );
    expect(chart.places.map(({ row }) => row)).toEqual([0, 6]);
    expect(notes).toEqual([
      "1 place has no reference system, so its position is unknown. Give it a reference system with ST_SetSRID in the query.",
      expect.stringMatching(/^1 place is not drawn: PostGIS gave no longitude and latitude/),
      "1 place is not on Earth: its coordinates are not valid degrees.",
      "2 rows have no place.",
      "1 shape is drawn with fewer points than it has.",
    ]);
  });

  it("explains itself if there is nothing to draw", () => {
    const reason = (...values: Value[]) =>
      prepareChart(result({ place: ["geometry", values] }), { type: "map", x: "place", series: [] });
    expect(reason(null)).toEqual({ state: "incompatible", reason: "No row has a place." });
    expect(reason("0101000000000000000000F03F0000000000000040")).toMatchObject({
      reason: expect.stringMatching(/ST_SetSRID/) as string,
    });
  });

  it("has a limit for places", () => {
    const { chart, notes } = map(
      { x: "place" },
      { place: ["geometry", Array.from({ length: mostPlaces + 5 }, () => point(1, 1))] },
    );
    expect(chart.places).toHaveLength(mostPlaces);
    expect(notes).toEqual(["5 more places are not drawn, because they would make the map slow."]);
  });

  it("counts the points that it draws, and not only rows", () => {
    const points = (count: number) =>
      JSON.stringify({ type: "MultiPoint", coordinates: Array.from({ length: count }, () => [1, 1]) });
    const { chart, notes } = map(
      { x: "place" },
      { place: ["geometry", [points(mostPlaces - 1), points(2), point(1, 1), point(2, 2)]] },
    );
    expect(chart.places.map(({ row }) => row)).toEqual([0, 2]);
    expect(notes).toEqual(["2 more places are not drawn, because they would make the map slow."]);
  });

  it("gives names a colour, and the rarest ones a grey", () => {
    const names = ["a", "a", "b", "b", "c", "c", "d", "d", "e", "e", "f", "f", "g", "g", "h", null];
    const { chart } = map(
      { x: "place", group: "name" },
      { place: ["geometry", names.map(() => point(1, 1))], name: ["text", names] },
    );
    expect(chart.series.map(({ label }) => label)).toEqual(["a", "b", "c", "d", "e", "f", "g", "Other (2)"]);
    expect(new Set(chart.series.map(({ color }) => color)).size).toBe(8);
    expect(chart.places[14]?.group.color).toBe("other");
  });

  it("has a scale of colours for numbers, with about as many places in each step", () => {
    const amounts = [...Array.from({ length: 10 }, (_, index) => String(index + 1)), "100000", null];
    const { chart } = map(
      { x: "place", group: "amount" },
      { place: ["geometry", amounts.map(() => point(1, 1))], amount: ["numeric", amounts] },
    );
    expect(chart.series.map(({ label, color }) => [label, color])).toEqual([
      ["1 to 2", "step-1"],
      ["3 to 4", "step-2"],
      ["5 to 6", "step-3"],
      ["7 to 8", "step-4"],
      ["9 to 100000", "step-5"],
      ["No number", "other"],
    ]);
    expect(chart.places[10]?.group.label).toBe("9 to 100000");
    expect(chart.scale).toBe("amount");
    expect(
      map(
        { x: "place", group: "amount", series: [{ column: "amount", label: "Revenue" }] },
        { place: ["geometry", [point(1, 1)]], amount: ["numeric", ["1"]] },
      ).chart.scale,
    ).toBe("Revenue");
    // A year is a name.
    expect(
      map({ x: "place", group: "year" }, { place: ["geometry", [point(1, 1)]], year: ["integer", ["2025"]] }).chart
        .scale,
    ).toBeUndefined();
    expect(
      map(
        { x: "place", group: "year" },
        { place: ["geometry", [point(1, 1), point(2, 2)]], year: ["integer", ["2025", "2026"]] },
      ).chart.series.map(({ label }) => label),
    ).toEqual(["2025", "2026"]);
  });

  it("makes the area of a point follow its number", () => {
    const { chart, notes } = map(
      { x: "place", size: "amount" },
      { place: ["geometry", [1, 2, 3, 4].map((n) => point(n, n))], amount: ["integer", ["100", "25", "-3", null]] },
    );
    expect(chart.places.map(({ size }) => size)).toEqual([1, 0.5, 0, 0]);
    expect(notes).toEqual(["2 places have no amount above zero, so they are drawn smallest."]);
  });

  it("describes a place with the chosen columns and where it is", () => {
    const { chart } = map(
      { latitude: "lat", longitude: "lng", size: "n", series: [{ column: "name" }, { column: "gone_id" }] },
      {
        lat: ["numeric", ["52.37"]],
        lng: ["numeric", ["-4.9"]],
        n: ["integer", ["1200"]],
        gone_id: ["integer", ["1200"]],
        name: ["text", ["<b>Shop</b>"]],
      },
    );
    expect(chart.describe(chart.places[0] ?? expect.fail())).toEqual([
      { label: "name", value: "<b>Shop</b>" },
      { label: "gone_id", value: "1200" },
      { label: "n", value: "1200" },
      { label: "Place", value: "52.37° N, 4.9° W" },
    ]);
  });
});

describe("the suggestion of a map", () => {
  it("finds columns with places", () => {
    expect(
      suggestChart(result({ id: ["integer", ["1"]], shape: ["geography", [point(1, 1)]], total: ["integer", ["2"]] })),
    ).toEqual({ type: "map", x: "shape", series: [{ column: "id" }, { column: "total" }] });
    expect(suggestChart(result({ store_lat: ["numeric", ["1"]], store_lng: ["numeric", ["2"]] }))).toEqual({
      type: "map",
      x: "",
      latitude: "store_lat",
      longitude: "store_lng",
      series: [],
    });
    expect(
      suggestChart(result({ place: ["jsonb", [null, '{"type": "Point", "coordinates": [1, 2]}']] })),
    ).toMatchObject({ type: "map", x: "place" });
  });

  it("finds encoded polylines by their name", () => {
    const line = "_p~iF~ps|U_ulLnnqC_mqNvxq`@";
    expect(suggestChart(result({ polyline: ["text", [line]], id: ["integer", ["1"]] }))).toMatchObject({
      type: "map",
      x: "polyline",
    });
    expect(suggestChart(result({ code: ["text", [line]], size: ["integer", ["1"]] }))).toMatchObject({ type: "bar" });
    expect(suggestChart(result({ path: ["text", ["/home/ada/files"]], size: ["integer", ["1"]] }))).toMatchObject({
      type: "bar",
    });
  });

  it("leaves other results alone", () => {
    expect(suggestChart(result({ settings: ["jsonb", ['{"a": 1}']], total: ["integer", ["2"]] }))).toMatchObject({
      type: "bar",
    });
    expect(suggestChart(result({ flat: ["numeric", ["1"]], along: ["numeric", ["2"]] }))?.type).not.toBe("map");
  });
});

it("links the makers of the pictures", () => {
  expect(readMakers("© OpenStreetMap contributors https://www.openstreetmap.org/copyright")).toEqual([
    { text: "© OpenStreetMap contributors", href: "https://www.openstreetmap.org/copyright" },
  ]);
  expect(readMakers("© A https://a.example, © B https://b.example")).toEqual([
    { text: "© A", href: "https://a.example" },
    { text: "© B", href: "https://b.example" },
  ]);
  expect(readMakers("Our own javascript:alert(1)")).toEqual([{ text: "Our own javascript:alert(1)" }]);
});
