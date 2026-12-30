import { hasReferenceSystem, placeText, writePosition } from "../results/places";
import { displayText, isNumeric, isReference, isTemporal, type ResultSet } from "../results/resultSet";
import { assignColors, type ColorSlot, colorSlots } from "./colors";
import { compareNumbers } from "./decimal";
import { type Format, nullLabel } from "./format";
import type { ChartPart } from "./part";
import { type Position, readPlace, readPosition, type ReadPlace, type Shapes } from "./geometry";
import type { Outlines } from "./mapParts";

/** A place in the scale of colours for numbers, `--chart-step-1` to `--chart-step-5`. */
type Step = `step-${1 | 2 | 3 | 4 | 5}`;
export type MapColor = ColorSlot | "other" | Step;

/** What has the same colour. */
export interface MapGroup {
  /** Stays the same when the result is refreshed. */
  key: string;
  label: string;
  color: MapColor;
}

/** A row that has a place. */
export interface MapPlace {
  row: number;
  shapes: Shapes;
  group: MapGroup;
  /** From 0 to 1, by the area of a circle. Undefined if nothing decides the size. */
  size: number | undefined;
  /** What a map has to show of it, if that is not all of its shapes. */
  main?: readonly Position[];
}

export interface MapChart {
  type: "map";
  places: readonly MapPlace[];
  /** What the colours mean. Empty if they mean nothing. */
  series: readonly MapGroup[];
  /** What the numbers of the colours are, if they are a scale. Names speak for themselves. */
  scale?: string;
  /** What people read of a place. The first one names it. */
  describe: (place: MapPlace) => readonly { label: string; value: string }[];
  partOf: (place: MapPlace) => ChartPart;
  /** What is below the places, if they bring it with them. Then the map asks nobody for pictures. */
  base?: Outlines;
  /** What paper says besides the drawing, because nobody can point at a place there. */
  words?: readonly string[];
}

export interface MapColumn {
  column: number;
  name: string;
  type: string;
}

export interface MapColumns {
  /** Either the column with the whole place, or the ones with its two numbers. */
  place: MapColumn | readonly [latitude: MapColumn, longitude: MapColumn];
  group: MapColumn | undefined;
  size: MapColumn | undefined;
  details: readonly MapColumn[];
  format: Format;
  known: Map<string, ColorSlot>;
}

/** More make a browser slow. A place can count several times, see drawnShapes. */
export const mostPlaces = 20_000;
export const mostPositions = 300_000;

/** How many shapes the browser draws for a place: one for each of its points, and one for all lines and all areas. */
const drawnShapes = ({ points, lines, areas }: Shapes) =>
  points.length + Math.min(lines.length, 1) + Math.min(areas.length, 1);

const count = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

/** Decides what a map draws, and says in words what it leaves out. */
export function prepareMap(
  result: ResultSet,
  columns: MapColumns,
): { chart: MapChart; notes: readonly string[] } | { reason: string } {
  const { place, group, size, details, format } = columns;
  const found: { row: number; shapes: Shapes }[] = [];
  const left = { none: 0, system: 0, unconverted: 0, outside: 0, unknown: 0, many: 0 };
  let [drawn, positions, simplified] = [0, 0, 0];
  for (let row = 0; row < result.rowCount; row++) {
    const read = readRow(result, row, place);
    if (read.state !== "place") {
      left[read.state === "empty" ? "none" : read.state]++;
    } else if (drawn + drawnShapes(read.shapes) > mostPlaces || positions + read.positions > mostPositions) {
      left.many++;
    } else {
      drawn += drawnShapes(read.shapes);
      positions += read.positions;
      simplified += read.simplified ? 1 : 0;
      found.push({ row, shapes: read.shapes });
    }
  }

  const notes: string[] = [];
  const note = (n: number, one: string, many: string) => {
    if (n > 0) {
      notes.push(count(n, one, many));
    }
  };
  const how = "Give it a reference system with ST_SetSRID in the query.";
  note(
    left.many,
    "more place is not drawn, because it would make the map slow.",
    "more places are not drawn, because they would make the map slow.",
  );
  note(
    left.system,
    `place has no reference system, so its position is unknown. ${how}`,
    `places have no reference system, so their positions are unknown. ${how.replace("it a", "them a")}`,
  );
  const why =
    "PostGIS gave no longitude and latitude. The user of the connection may lack the right to use the schema of PostGIS or to read its table spatial_ref_sys, " +
    "a place may be outside the area of its reference system, or a map cannot draw the shape.";
  note(left.unconverted, `place is not drawn: ${why}`, `places are not drawn: ${why}`);
  note(
    left.outside,
    "place is not on Earth: its coordinates are not valid degrees.",
    "places are not on Earth: their coordinates are not valid degrees.",
  );
  note(left.unknown, "value is not a place.", "values are not places.");
  if (found.length === 0) {
    return { reason: notes.join(" ") || "No row has a place." };
  }
  note(left.none, "row has no place.", "rows have no place.");
  note(
    simplified,
    "shape is drawn with fewer points than it has.",
    "shapes are drawn with fewer points than they have.",
  );

  const rows = found.map(({ row }) => row);
  const groups =
    group === undefined
      ? undefined
      : isScale(group)
        ? stepsOf(
            rows.map((row) => result.value(row, group.column)),
            format,
          )
        : namesOf(result, rows, group, columns);
  const sizes = size === undefined ? undefined : sizesOf(result, rows, size);
  if (sizes !== undefined && sizes.without > 0) {
    notes.push(
      `${count(sizes.without, "place has", "places have")} no ${size?.name ?? ""} above zero, so ${sizes.without === 1 ? "it is" : "they are"} drawn smallest.`,
    );
  }
  const only: MapGroup = { key: "all", label: "", color: 1 };
  const shown = [
    ...new Map(
      [...details, group, size].flatMap((column) => (column === undefined ? [] : [[column.column, column]])),
    ).values(),
  ];
  // What names a place comes first, and that is rarely a number.
  shown.sort((a, b) => Number(isNumeric(a.type)) - Number(isNumeric(b.type)));
  return {
    notes,
    chart: {
      type: "map",
      places: found.map(({ row, shapes }, index) => ({
        row,
        shapes,
        group: groups?.of(index) ?? only,
        size: sizes?.of(index),
      })),
      series: groups?.all ?? [],
      ...(group !== undefined && isScale(group)
        ? { scale: details.find(({ column }) => column === group.column)?.name ?? group.name }
        : {}),
      describe: ({ row }) => [
        ...shown.map(({ column, name, type }) => ({
          label: name,
          value: written(result.value(row, column), type, name, format),
        })),
        { label: "Place", value: describePlace(result, row, place) },
      ],
      partOf: ({ row }) => ({ result, rows: [row], places: [] }),
    },
  };
}

const isPair = (place: MapColumns["place"]): place is readonly [MapColumn, MapColumn] => Array.isArray(place);

function readRow(
  result: ResultSet,
  row: number,
  place: MapColumns["place"],
): ReadPlace | { state: "system" | "unconverted" } {
  if (isPair(place)) {
    const [latitude, longitude] = place.map(({ column }) => result.value(row, column));
    return typeof latitude !== "string" || typeof longitude !== "string"
      ? { state: "empty" }
      : readPosition(latitude, longitude);
  }
  const value = result.value(row, place.column);
  if (value === null) {
    return { state: "empty" };
  }
  const known = hasReferenceSystem(value);
  return known === undefined ? readPlace(value) : { state: known ? "unconverted" : "system" };
}

function describePlace(result: ResultSet, row: number, place: MapColumns["place"]): string {
  if (isPair(place)) {
    return writePosition(Number(result.value(row, place[0].column)), Number(result.value(row, place[1].column)));
  }
  return placeText(result.value(row, place.column) ?? "") ?? "Line";
}

function written(value: string | null, type: string, name: string, format: Format): string {
  if (value === null) {
    return nullLabel;
  }
  if (isNumeric(type)) {
    return isReference(name) ? value : format.number(value);
  }
  return isTemporal(type) ? format.date(value, type !== "date") : value === "" ? "(empty)" : displayText(value, type);
}

/** Numbers that name something, such as a year, are no amounts. */
const isScale = ({ type, name }: MapColumn) => isNumeric(type) && !isReference(name);

interface Groups {
  all: readonly MapGroup[];
  of: (index: number) => MapGroup;
}

/** A colour for each name. If there are too many, the ones with the fewest places share a grey. */
function namesOf(
  result: ResultSet,
  rows: readonly number[],
  { column, type, name }: MapColumn,
  { format, known }: MapColumns,
): Groups {
  const values = rows.map((row) => result.value(row, column));
  const counts = new Map<string | null, number>();
  for (const value of values) {
    counts.set(value, (counts.get(value) ?? 0) + 1);
  }
  const all = [...counts.keys()];
  const most = all.length > colorSlots.length ? colorSlots.length - 1 : colorSlots.length;
  const largest = new Set([...all].sort((a, b) => (counts.get(b) ?? 0) - (counts.get(a) ?? 0)).slice(0, most));
  const named = all.filter((value) => largest.has(value));
  const keys = named.map((value) => value ?? "\0NULL");
  const colors = assignColors(keys, known);
  const groups = new Map(
    named.map((value, index): [string | null, MapGroup] => [
      value,
      { key: keys[index] ?? "", label: written(value, type, name, format), color: colors[index] ?? 1 },
    ]),
  );
  const others: MapGroup = {
    key: "other",
    label: `Other (${(all.length - named.length).toLocaleString("en")})`,
    color: "other",
  };
  return {
    all: [...groups.values(), ...(all.length > named.length ? [others] : [])],
    of: (index) => groups.get(values[index] ?? null) ?? others,
  };
}

const steps: readonly Step[] = ["step-1", "step-2", "step-3", "step-4", "step-5"];

/** Five colours for numbers, from low to high. About as many places have each of them, so a single large value does not make the others look the same. */
export function stepsOf(values: readonly (string | null)[], format: Format): Groups {
  const isNumber = (value: string | null | undefined): value is string =>
    value !== null && value !== undefined && !Number.isNaN(Number(value));
  const sorted = values.filter(isNumber).sort(compareNumbers);
  const different = sorted.filter(
    (value, index) => index === 0 || compareNumbers(value, sorted[index - 1] ?? "") !== 0,
  );
  const starts =
    different.length <= steps.length
      ? different
      : steps
          .map((_, step) => sorted[Math.floor((step * sorted.length) / steps.length)] ?? "")
          .filter((value, index, all) => index === 0 || compareNumbers(value, all[index - 1] ?? "") !== 0);
  const stepOf = (value: string) => starts.findLastIndex((start) => compareNumbers(start, value) <= 0);
  const ends: string[] = [];
  for (const value of different) {
    ends[stepOf(value)] = value;
  }
  const groups = starts.map((start, index): MapGroup => {
    const end = ends[index] ?? start;
    // Few colours are far apart.
    const color =
      steps[starts.length === 1 ? 2 : Math.round((index * (steps.length - 1)) / (starts.length - 1))] ?? "step-3";
    return {
      key: `step ${String(index + 1)}`,
      label:
        compareNumbers(start, end) === 0 ? format.number(start) : `${format.number(start)} to ${format.number(end)}`,
      color,
    };
  });
  const none: MapGroup = { key: "none", label: "No number", color: "other" };
  const hasNone = sorted.length < values.length;
  return {
    all: [...groups, ...(hasNone ? [none] : [])],
    of: (index) => {
      const value = values[index];
      return isNumber(value) ? (groups[stepOf(value)] ?? none) : none;
    },
  };
}

function sizesOf(result: ResultSet, rows: readonly number[], { column }: MapColumn) {
  const numbers = rows.map((row) => Number(result.value(row, column) ?? Number.NaN));
  const isSize = (value: number) => value > 0 && Number.isFinite(value);
  const largest = numbers.reduce((most, value) => (isSize(value) ? Math.max(most, value) : most), 0);
  return {
    without: numbers.filter((value) => !isSize(value)).length,
    of: (index: number) => {
      const value = numbers[index] ?? Number.NaN;
      return isSize(value) ? Math.sqrt(value / largest) : 0;
    },
  };
}
