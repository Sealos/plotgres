// Reads the shapefiles of Natural Earth, and writes lines as encoded polylines.
import { readFileSync } from "node:fs";

/** Of a degree, in what is written. */
export const decimals = 2;
export type Position = readonly [longitude: number, latitude: number];

/** The parts of each line or area of a shapefile. The format: https://www.esri.com/library/whitepapers/pdfs/shapefile.pdf */
export function readShapes(path: string): Position[][][] {
  const file = readFileSync(path);
  const shapes: Position[][][] = [];
  for (let at = 100; at < file.length; at += 8 + file.readInt32BE(at + 4) * 2) {
    const record = at + 8;
    const kind = file.readInt32LE(record);
    if (kind !== 3 && kind !== 5) {
      throw new Error(`${path} has a shape of the kind ${String(kind)}`);
    }
    const [partCount, pointCount] = [file.readInt32LE(record + 36), file.readInt32LE(record + 40)];
    const starts = Array.from({ length: partCount }, (_, part) => file.readInt32LE(record + 44 + 4 * part));
    const points = record + 44 + 4 * partCount;
    shapes.push(
      starts.map((start, part) => {
        const end = starts[part + 1] ?? pointCount;
        return Array.from(
          { length: end - start },
          (_, index) =>
            [
              file.readDoubleLE(points + 16 * (start + index)),
              file.readDoubleLE(points + 16 * (start + index) + 8),
            ] as const,
        );
      }),
    );
  }
  return shapes;
}

function encodeNumber(value: number): string {
  let rest = value < 0 ? ~(value << 1) : value << 1;
  let text = "";
  for (; rest >= 32; rest >>= 5) {
    text += String.fromCharCode((32 | (rest & 31)) + 63);
  }
  return text + String.fromCharCode(rest + 63);
}

export function encode(line: readonly Position[]): string {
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

/** The table beside a shapefile, with a row for each shape. The format: https://www.dbase.com/Knowledgebase/INT/db7_file_fmt.htm */
export function readTable(path: string): Record<string, string>[] {
  const file = readFileSync(path);
  const [count, start, length] = [file.readUInt32LE(4), file.readUInt16LE(8), file.readUInt16LE(10)];
  const fields: { name: string; size: number }[] = [];
  for (let at = 32; file[at] !== 13; at += 32) {
    fields.push({ name: file.toString("latin1", at, at + 11).replace(/\0.*$/, ""), size: file[at + 16] ?? 0 });
  }
  return Array.from({ length: count }, (_, row) => {
    let at = start + row * length + 1;
    return Object.fromEntries(
      fields.map(({ name, size }) => [
        name,
        file
          .toString("utf8", at, (at += size))
          .replaceAll("\0", "")
          .trim(),
      ]),
    );
  });
}
