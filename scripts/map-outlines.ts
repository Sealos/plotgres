// Makes web/src/charts/outlines.json, the coastlines and borders below a map, from two files of Natural Earth:
//
//   https://naciscdn.org/naturalearth/50m/physical/ne_50m_land.zip
//   https://naciscdn.org/naturalearth/50m/cultural/ne_50m_admin_0_boundary_lines_land.zip
//
//   node scripts/map-outlines.ts ne_50m_land.shp ne_50m_admin_0_boundary_lines_land.shp
//
// Natural Earth is in the public domain. Each outline is an encoded polyline with two decimals, which is about a
// kilometre, and so finer than the source.
import { writeFileSync } from "node:fs";

import { encode, readShapes } from "./shapefile.ts";

const [, , land, borders] = process.argv;
if (land === undefined || borders === undefined) {
  throw new Error("Usage: node scripts/map-outlines.ts <land.shp> <borders.shp>");
}
const target = `${import.meta.dirname}/../web/src/charts/outlines.json`;
writeFileSync(
  target,
  `${JSON.stringify({ land: readShapes(land).flat().map(encode), borders: readShapes(borders).flat().map(encode) })}\n`,
);
