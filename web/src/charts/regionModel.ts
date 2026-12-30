import type { ResultSet, Value } from "../results/resultSet";
import type { Countries, Country } from "./countries";
import { averageDigits, type Combine, combineValues, compareNumbers, decimalsOf } from "./decimal";
import { createFormat, type FormatSpec, nullLabel } from "./format";
import { cutName } from "./mapParts";
import { type MapChart, type MapColumn, type MapPlace, stepsOf } from "./mapModel";

export interface RegionColumns {
  place: MapColumn;
  value: MapColumn;
  combine: Combine;
  format: FormatSpec | undefined;
}

/** A country below this size, in degrees, has a point too. On a map of the world, nobody would see or hit its shape. */
const smallest = 1.5;
/** So many names that fit no country are in the note. Whoever wants to read the others asks for them. */
export const namesInNote = 10;

const count = (n: number, one: string, many: string) => `${n.toLocaleString("en")} ${n === 1 ? one : many}`;

/** Colours the countries that rows are about, and says which rows are about none. */
export function prepareRegions(
  result: ResultSet,
  { place, value, combine, format: formats }: RegionColumns,
  { find, outlines }: Countries,
):
  | { chart: MapChart; notes: readonly string[]; unplaced: readonly string[] }
  | { reason: string; unplaced: readonly string[] } {
  const found = new Map<Country, number[]>();
  const unknown = new Set<string>();
  let [without, lost] = [0, 0];
  for (let row = 0; row < result.rowCount; row++) {
    const text = result.value(row, place.column);
    if (text === null || text.trim() === "") {
      without++;
      continue;
    }
    const country = find(text);
    if (country === undefined) {
      unknown.add(text);
      lost++;
    } else {
      const rows = found.get(country) ?? [];
      rows.push(row);
      found.set(country, rows);
    }
  }
  const notes: string[] = [];
  if (lost > 0) {
    const names = [...unknown]
      .slice(0, namesInNote)
      .map((name) => `"${cutName(name)}"`)
      .join(", ");
    const more = unknown.size > namesInNote ? ` and ${(unknown.size - namesInNote).toLocaleString("en")} more` : "";
    notes.push(
      `${count(lost, "row is", "rows are")} not on the map, because no country is called ${names}${more}. A country is found by its ISO code or its name.`,
    );
  }
  if (without > 0) {
    notes.push(`${count(without, "row has", "rows have")} no ${place.name}.`);
  }
  const unplaced = [...unknown].slice(namesInNote);
  if (found.size === 0) {
    return { reason: notes.join(" ") || "No row has a country.", unplaced };
  }
  const shared = [...found].filter(([, rows]) => rows.length > 1);
  const [example] = shared;
  if (combine === "none" && example !== undefined) {
    return {
      reason: `${count(example[1].length, "row is", "rows are")} about ${example[0].name}. Choose how to combine rows, or group by "${place.name}" in the query.`,
      unplaced,
    };
  }
  if (shared.length > 0) {
    notes.push(`${count(shared.length, "country has", "countries have")} several rows, which are combined.`);
  }

  // The smallest ones last, so that they lie above the others.
  const countries = [...found].sort(([a], [b]) => b.size - a.size);
  const values = countries.map(([, rows]): Value =>
    rows.length === 1
      ? result.value(rows[0] ?? 0, value.column)
      : combineValues(
          rows.map((row) => result.value(row, value.column)),
          combine,
        ),
  );
  const digits =
    combine === "average" && shared.length > 0
      ? Math.max(0, ...values.map((text) => Math.min(decimalsOf(text ?? "") ?? 0, averageDigits)))
      : undefined;
  const format = createFormat(formats, undefined, digits);
  const groups = stepsOf(values, format);
  const write = (text: Value) => (text === null ? nullLabel : format.number(text));
  const nameOf = (country: Country, rows: readonly number[]) =>
    rows.length === 1 ? (result.value(rows[0] ?? 0, place.column) ?? country.name) : country.name;
  const about = new Map<MapPlace, { country: Country; rows: readonly number[]; text: Value }>();
  const places = countries.map(([country, rows], index): MapPlace => {
    const [[south, west] = [0, 0], [north, east] = [0, 0]] = country.main;
    const shapes =
      country.size < smallest
        ? { ...country.shapes, points: [[(south + north) / 2, (west + east) / 2] as [number, number]] }
        : country.shapes;
    const drawn: MapPlace = { row: rows[0] ?? 0, shapes, group: groups.of(index), size: undefined, main: country.main };
    about.set(drawn, { country, rows, text: values[index] ?? null });
    return drawn;
  });
  const ranked = [...about.values()].sort((a, b) =>
    a.text === null ? 1 : b.text === null ? -1 : compareNumbers(b.text, a.text),
  );
  return {
    notes,
    unplaced,
    chart: {
      type: "map",
      places,
      series: groups.all,
      scale: value.name,
      base: outlines,
      words: ranked.map(({ country, rows, text }) => `${nameOf(country, rows)}: ${write(text)}`),
      describe: (at) => {
        const known = about.get(at);
        if (known === undefined) {
          return [];
        }
        const { country, rows, text } = known;
        const name = nameOf(country, rows);
        return [
          { label: place.name, value: name },
          { label: value.name, value: write(text) },
          // A code alone does not tell everybody which country it is.
          ...(name === country.name ? [] : [{ label: "Country", value: country.name }]),
          ...(rows.length === 1 ? [] : [{ label: "Rows", value: rows.length.toLocaleString("en") }]),
        ];
      },
      partOf: (at) => ({ result, rows: about.get(at)?.rows ?? [], places: [place.column], column: value.column }),
    },
  };
}
