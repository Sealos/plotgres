// Makes web/src/charts/countries.json, the shapes of the countries for a map of regions, from a file of Natural Earth:
//
//   https://naciscdn.org/naturalearth/50m/cultural/ne_50m_admin_0_countries.zip
//
//   node scripts/map-countries.ts ne_50m_admin_0_countries
//
// The name has no ending, because it reads the .shp and the .dbf. Natural Earth is in the public domain. Two countries share
// the line between them, so it is there once, and no gap opens when it is drawn with fewer points.
import { writeFileSync } from "node:fs";

import { decimals, encode, type Position, readShapes, readTable } from "./shapefile.ts";

/** How far a line may be from the one of the source, in degrees, and as a part of the size of the smallest country beside it. */
const furthest = 0.06;
const furthestShare = 0.02;
/** Islands that are smaller than this, in degrees, are left out if their country has larger parts. */
const smallestIsland = 0.25;

const [, , source] = process.argv;
if (source === undefined) {
  throw new Error("Usage: node scripts/map-countries.ts <ne_50m_admin_0_countries without its ending>");
}

type Ring = readonly Position[];
const unit = 10 ** decimals;
const keyOf = ([x, y]: Position) => `${String(x)} ${String(y)}`;
const sizeOf = (ring: Ring) => {
  const [xs, ys] = [ring.map(([x]) => x), ring.map(([, y]) => y)];
  return Math.max(Math.max(...xs) - Math.min(...xs), Math.max(...ys) - Math.min(...ys));
};
const areaOf = (ring: Ring) =>
  ring.reduce((sum, [x, y], index) => {
    const [nextX, nextY] = ring[(index + 1) % ring.length] ?? [0, 0];
    return sum + (x * nextY - nextX * y) / 2;
  }, 0);
const contains = (ring: Ring, [x, y]: Position) =>
  ring.reduce((isIn, [x1, y1], index) => {
    const [x2, y2] = ring[(index + 1) % ring.length] ?? [0, 0];
    return y1 > y !== y2 > y && x < ((x2 - x1) * (y - y1)) / (y2 - y1) + x1 ? !isIn : isIn;
  }, false);

/** The points of a ring on the grid of what is written, each one once. The last one is not the first again. */
function onGrid(ring: Ring): Ring {
  const rounded = ring.map(([x, y]): Position => [Math.round(x * unit) / unit, Math.round(y * unit) / unit]);
  const points = rounded.filter((point, index) => index === 0 || keyOf(point) !== keyOf(rounded[index - 1] ?? [0, 0]));
  return points.length > 1 && keyOf(points[0] ?? [0, 0]) === keyOf(points.at(-1) ?? [0, 0])
    ? points.slice(0, -1)
    : points;
}

/** Leaves out the points that are close to the line between others. Douglas and Peucker found out how. */
function simplified(line: Ring, tolerance: number): Ring {
  const [first, last] = [line[0], line.at(-1)];
  if (first === undefined || last === undefined || line.length < 3) {
    return line;
  }
  const [dx, dy] = [last[0] - first[0], last[1] - first[1]];
  const length = Math.hypot(dx, dy);
  let [most, at] = [0, 0];
  line.forEach(([x, y], index) => {
    const distance =
      length === 0
        ? Math.hypot(x - first[0], y - first[1])
        : Math.abs(dy * (x - first[0]) - dx * (y - first[1])) / length;
    if (distance > most) {
      [most, at] = [distance, index];
    }
  });
  return most <= tolerance
    ? [first, last]
    : [...simplified(line.slice(0, at + 1), tolerance).slice(0, -1), ...simplified(line.slice(at), tolerance)];
}

const rows = readTable(`${source}.dbf`);
const countries = readShapes(`${source}.shp`).map((shape, index) => {
  const rings = shape.map(onGrid).filter((ring) => ring.length > 2);
  const largest = Math.max(...rings.map((ring) => Math.abs(areaOf(ring))));
  const kept = rings.filter((ring) => sizeOf(ring) >= smallestIsland || Math.abs(areaOf(ring)) >= largest / 20);
  return { row: rows[index] ?? {}, rings: kept, size: Math.max(...kept.map(sizeOf)) };
});

// A line begins and ends where the neighbours of a point are not the same in every ring.
const neighbours = new Map<string, string>();
const ends = new Set<string>();
const users = new Map<string, number>();
for (const { rings, size } of countries) {
  for (const ring of rings) {
    ring.forEach((point, index) => {
      const pair = [ring.at(index - 1), ring[(index + 1) % ring.length]]
        .map((other) => keyOf(other ?? [0, 0]))
        .sort()
        .join("|");
      const key = keyOf(point);
      if ((neighbours.get(key) ?? pair) !== pair) {
        ends.add(key);
      }
      neighbours.set(key, pair);
      users.set(key, Math.min(users.get(key) ?? Infinity, size));
    });
  }
}

const lines: string[] = [];
const known = new Map<string, number>();
/** The number of a line, or its complement if it is drawn the other way round. */
function numberOf(line: Ring): number {
  const [own, reversed] = [line.map(keyOf).join("|"), [...line].reverse().map(keyOf).join("|")];
  const found = known.get(own);
  const other = known.get(reversed);
  if (found !== undefined) {
    return found;
  }
  if (other !== undefined) {
    return ~other;
  }
  const smallest = Math.min(...line.map((point) => users.get(keyOf(point)) ?? Infinity));
  known.set(own, lines.length);
  const tolerance = Math.min(furthest, smallest * furthestShare);
  // A ring of its own has no line between its ends, so it is cut into two.
  const isRing = keyOf(line[0] ?? [0, 0]) === keyOf(line.at(-1) ?? [0, 0]);
  const middle = Math.floor(line.length / 2);
  const points = isRing
    ? [...simplified(line.slice(0, middle + 1), tolerance).slice(0, -1), ...simplified(line.slice(middle), tolerance)]
    : simplified(line, tolerance);
  lines.push(encode(points));
  return lines.length - 1;
}

function linesOf(ring: Ring): number[] {
  const start = Math.max(
    ring.findIndex((point) => ends.has(keyOf(point))),
    0,
  );
  const turned = [...ring.slice(start), ...ring.slice(0, start)];
  const closed = [...turned, turned[0] ?? [0, 0]] as Position[];
  const numbers: number[] = [];
  let from = 0;
  for (let index = 1; index < closed.length; index++) {
    if (index === closed.length - 1 || ends.has(keyOf(closed[index] ?? [0, 0]))) {
      numbers.push(numberOf(closed.slice(from, index + 1)));
      from = index;
    }
  }
  return numbers;
}

const written = countries
  .map(({ row, rings }) => {
    // In a shapefile, the outline of an area goes clockwise and a hole in it the other way.
    const outlines = rings.filter((ring) => areaOf(ring) < 0);
    const holes = rings.filter((ring) => areaOf(ring) > 0);
    const areas = outlines.map((outline) =>
      [outline, ...holes.filter((hole) => contains(outline, hole[0] ?? [0, 0]))].map(linesOf),
    );
    const isCode = (text: string | undefined) => text !== undefined && text !== "" && !text.startsWith("-");
    // Two small territories have the code of their country, which is another shape.
    const isPart = row.ISO_A2 === "-99" && row.TYPE === "Dependency";
    const code = isCode(row.ISO_A2_EH) && !isPart ? row.ISO_A2_EH : "";
    return {
      name: row.NAME_LONG ?? "",
      code,
      code3: code === "" ? "" : isCode(row.ISO_A3_EH) ? row.ISO_A3_EH : row.ISO_A2_EH === "XK" ? "XKX" : "",
      number: code !== "" && isCode(row.ISO_N3_EH) ? row.ISO_N3_EH : "",
      areas,
    };
  })
  .sort((a, b) => a.name.localeCompare(b.name, "en"));
writeFileSync(
  `${import.meta.dirname}/../web/src/charts/countries.json`,
  `${JSON.stringify({ lines, countries: written })}\n`,
);
