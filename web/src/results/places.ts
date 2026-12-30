import type { ResultColumn } from "./resultSet";

/** Whether PostGIS made the column. The server sends its values as GeoJSON in longitude and latitude. */
export const isPlaceType = (type: string) => type === "geometry" || type === "geography";

/** What PostGIS writes itself, for places that the server did not convert. */
const binary = /^[\dA-F]{10,}$/i;

/** Whether a value in PostGIS's own form says which reference system its coordinates have. Undefined for anything else. */
export function hasReferenceSystem(value: string): boolean | undefined {
  if (!binary.test(value.slice(0, 64))) {
    return undefined;
  }
  // One byte for the order of the others, then four for the kind, whose highest ones have the flags.
  const flags = value.startsWith("01") ? value.slice(8, 10) : value.slice(2, 4);
  return (parseInt(flags, 16) & 0x20) !== 0;
}

const words: Record<string, string> = {
  LineString: "Line",
  MultiLineString: "Line",
  Polygon: "Area",
  MultiPolygon: "Area",
};
const kinds = /"type"\s*:\s*"(Point|MultiPoint|LineString|MultiLineString|Polygon|MultiPolygon|GeometryCollection)"/;

const degrees = (value: number, positive: string, negative: string) => {
  const rounded = Math.round(Math.abs(value) * 1e5) / 1e5;
  return `${String(rounded)}° ${value < 0 && rounded > 0 ? negative : positive}`;
};
export const writePosition = (latitude: number, longitude: number) =>
  `${degrees(latitude, "N", "S")}, ${degrees(longitude, "E", "W")}`;

/**
 * A place in words, or undefined if the value is none. internal/readable/place.go has the same rules, and
 * placeCases.json examples that the tests of both check.
 */
export function placeText(value: string): string | undefined {
  const known = hasReferenceSystem(value);
  if (known !== undefined) {
    return known ? "Place that was not converted" : "Place without a reference system";
  }
  const kind = value.startsWith("{") ? kinds.exec(value)?.[1] : undefined;
  if (kind === undefined) {
    return undefined;
  }
  if (kind === "GeometryCollection") {
    return "Several shapes";
  }
  if (/"coordinates"\s*:\s*\[\s*\]/.test(value)) {
    return "Empty place";
  }
  if (kind === "Point") {
    const [, longitude, latitude] =
      /"coordinates"\s*:\s*\[\s*(-?[\d.]+(?:e[-+]?\d+)?)\s*,\s*(-?[\d.]+(?:e[-+]?\d+)?)/i.exec(value) ?? [];
    return longitude === undefined || latitude === undefined
      ? "Point"
      : writePosition(Number(latitude), Number(longitude));
  }
  const count = Number(/^\{"points":(\d+),/.exec(value)?.[1] ?? value.match(/\d\s*\]/g)?.length ?? 0);
  const written = count.toLocaleString("en");
  const word = words[kind];
  const points = count === 1 ? "point" : "points";
  return word === undefined ? `${written} ${points}` : `${word} with ${written} ${points}`;
}

/** How a table writes the places of a column, or undefined if it has none. */
export const placeWriter = ({ type }: Pick<ResultColumn, "type">) =>
  isPlaceType(type) ? (value: string) => placeText(value) ?? value : undefined;
