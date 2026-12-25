import { decodePolyline, type Position } from "./geometry";

// What a map on the screen and one on paper have in common.

export interface Outlines {
  land: readonly Position[][];
  borders: readonly Position[][];
}

let outlines: Outlines | undefined;

/** Those that were loaded before. Printing from the menu of the browser cannot wait for them. */
export const knownOutlines = () => outlines;

/** The coastlines and borders of Natural Earth that come with Plotgres, as scripts/map-outlines.ts writes them. */
export async function loadOutlines(): Promise<Outlines> {
  if (outlines === undefined) {
    const { land, borders } = (await import("./outlines.json")).default;
    const decode = (lines: readonly string[]) => lines.map((line) => decodePolyline(line, 2) ?? []);
    outlines = { land: decode(land), borders: decode(borders) };
  }
  return outlines;
}

/** Where a single place is all there is, the map shows its surroundings: a coast on outlines, a street on tiles. */
export const closest = { outlines: 6, tiles: 14 };

/** So many numbers of countries are written on paper. More are a table, which people can print too. */
export const mostWords = 60;

/** A text that is no country can be of any length. */
export const cutName = (name: string) => (name.length > 40 ? `${name.slice(0, 40)}…` : name);

export const smallestRadius = 4;
export const largestRadius = 22;

/** The radius of points without a size. Many points would hide each other. */
export const radiusOfMany = (count: number) => (count > 5000 ? 2.5 : count > 1000 ? 3.5 : 5.5);

export const placeCount = (count: number) => (count === 1 ? "1 place" : `${count.toLocaleString("en")} places`);
