import { expect, it } from "vitest";

import type { Position } from "./geometry";
import type { MapPlace } from "./mapModel";
import { frameOf, project, tilesOf } from "./PaperMap";

const placeAt = (...points: Position[]) => ({ shapes: { points, lines: [], areas: [] } }) as unknown as MapPlace;
const cities = [placeAt([52.37, 4.9]), placeAt([38.72, -9.14]), placeAt([41.12, 16.87])];

it("shows every place, whatever the shape of the drawing is", () => {
  for (const [width, height] of [[340, 260], [700, 200], [150, 400]] as const) {
    const { scale, x, y } = frameOf(cities, undefined, false, width, height);
    for (const [point] of cities.map(({ shapes }) => shapes.points)) {
      const at = project(point ?? [0, 0]);
      const [left, top] = [(at.x - x) * scale, (at.y - y) * scale];
      expect(left > 10 && left < width - 10 && top > 10 && top < height - 10, `${String(left)} ${String(top)}`).toBe(true);
    }
  }
});

it("shows all of what somebody moved the map to", () => {
  const view: [Position, Position] = [[44, 8], [46, 12]];
  const { scale, x, y } = frameOf(cities, view, false, 300, 300);
  const [west, east] = [project([44, 8]), project([46, 12])];
  expect((west.x - x) * scale).toBeGreaterThanOrEqual(-1e-6);
  expect((east.x - x) * scale).toBeLessThanOrEqual(300 + 1e-6);
  expect((east.y - y) * scale).toBeGreaterThanOrEqual(-1e-6);
  // And not much more.
  expect((east.x - west.x) * scale).toBeGreaterThan(200);
});

it("shows the surroundings of a single place", () => {
  const [near, far] = [frameOf([placeAt([52, 4])], undefined, true, 300, 200), frameOf([placeAt([52, 4])], undefined, false, 300, 200)];
  expect(near.scale).toBe(256 * 2 ** 14);
  expect(far.scale).toBe(256 * 2 ** 6);
});

it("covers the drawing with pictures, also across the edge of the world", () => {
  const frame = { scale: 512, x: 0.9, y: 0.4 };
  const tiles = tilesOf("https://tiles.example.com/{z}/{x}/{y}{r}.png", frame, 200, 100);
  expect(tiles.map(({ href }) => href)).toEqual(["https://tiles.example.com/1/1/0.png", "https://tiles.example.com/1/0/0.png", "https://tiles.example.com/1/1/1.png", "https://tiles.example.com/1/0/1.png"]);
  expect(Math.min(...tiles.map(({ left }) => left))).toBeLessThanOrEqual(0);
  expect(Math.max(...tiles.map(({ left, size }) => left + size))).toBeGreaterThanOrEqual(200);
});
