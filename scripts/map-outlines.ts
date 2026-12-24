// Makes web/src/charts/outlines.json, the coastlines and borders below a map, from two files of Natural Earth:
//
//   https://naciscdn.org/naturalearth/50m/physical/ne_50m_land.zip
//   https://naciscdn.org/naturalearth/50m/cultural/ne_50m_admin_0_boundary_lines_land.zip
//
//   node scripts/map-outlines.ts ne_50m_land.shp ne_50m_admin_0_boundary_lines_land.shp
//
// Natural Earth is in the public domain. Each outline is an encoded polyline with two decimals, which is about a
// kilometre, and so finer than the source.
import { readFileSync, writeFileSync } from "node:fs";

const decimals = 2;
type Position = readonly [longitude: number, latitude: number];

/** The parts of all lines or areas of a shapefile. The format: https://www.esri.com/library/whitepapers/pdfs/shapefile.pdf */
function readShapes(path: string): Position[][] {
  const file = readFileSync(path);
  const parts: Position[][] = [];
  for (let at = 100; at < file.length; at += 8 + file.readInt32BE(at + 4) * 2) {
    const record = at + 8;
    const kind = file.readInt32LE(record);
    if (kind !== 3 && kind !== 5) {
      throw new Error(`${path} has a shape of the kind ${String(kind)}`);
    }
    const [partCount, pointCount] = [file.readInt32LE(record + 36), file.readInt32LE(record + 40)];
    const starts = Array.from({ length: partCount }, (_, part) => file.readInt32LE(record + 44 + 4 * part));
    const points = record + 44 + 4 * partCount;
    starts.forEach((start, part) => {
      const end = starts[part + 1] ?? pointCount;
      parts.push(Array.from({ length: end - start }, (_, index) =>
        [file.readDoubleLE(points + 16 * (start + index)), file.readDoubleLE(points + 16 * (start + index) + 8)] as const));
    });
  }
  return parts;
}

function encodeNumber(value: number): string {
  let rest = value < 0 ? ~(value << 1) : value << 1;
  let text = "";
  for (; rest >= 32; rest >>= 5) {
    text += String.fromCharCode((32 | (rest & 31)) + 63);
  }
  return text + String.fromCharCode(rest + 63);
}

function encode(line: readonly Position[]): string {
  let [x, y, text] = [0, 0, ""];
  for (const position of line) {
    const [nextX, nextY] = position.map((degrees) => Math.round(degrees * 10 ** decimals)) as [number, number];
    if (text === "" || nextX !== x || nextY !== y) {
      text += encodeNumber(nextY - y) + encodeNumber(nextX - x);
    }
    [x, y] = [nextX, nextY];
  }
  return text;
}

const [, , land, borders] = process.argv;
if (land === undefined || borders === undefined) {
  throw new Error("Usage: node scripts/map-outlines.ts <land.shp> <borders.shp>");
}
const target = `${import.meta.dirname}/../web/src/charts/outlines.json`;
writeFileSync(target, `${JSON.stringify({ land: readShapes(land).map(encode), borders: readShapes(borders).map(encode) })}\n`);
