import { render, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Position } from "./geometry";
import { MapBackgroundContext } from "./mapBackground";
import type { MapChart, MapPlace } from "./mapModel";
import { PaperContext } from "./paper";
import { frameOf, PaperMap, project, tilesOf } from "./PaperMap";

const placeAt = (...points: Position[]) => ({ shapes: { points, lines: [], areas: [] } }) as unknown as MapPlace;
const cities = [placeAt([52.37, 4.9]), placeAt([38.72, -9.14]), placeAt([41.12, 16.87])];

it("shows every place, whatever the shape of the drawing is", () => {
  for (const [width, height] of [
    [340, 260],
    [700, 200],
    [150, 400],
  ] as const) {
    const { scale, x, y } = frameOf(cities, undefined, false, width, height);
    for (const [point] of cities.map(({ shapes }) => shapes.points)) {
      const at = project(point ?? [0, 0]);
      const [left, top] = [(at.x - x) * scale, (at.y - y) * scale];
      expect(left > 10 && left < width - 10 && top > 10 && top < height - 10, `${String(left)} ${String(top)}`).toBe(
        true,
      );
    }
  }
});

it("shows all of what somebody moved the map to", () => {
  const view: [Position, Position] = [
    [44, 8],
    [46, 12],
  ];
  const { scale, x, y } = frameOf(cities, view, false, 300, 300);
  const [west, east] = [project([44, 8]), project([46, 12])];
  expect((west.x - x) * scale).toBeGreaterThanOrEqual(-1e-6);
  expect((east.x - x) * scale).toBeLessThanOrEqual(300 + 1e-6);
  expect((east.y - y) * scale).toBeGreaterThanOrEqual(-1e-6);
  // And not much more.
  expect((east.x - west.x) * scale).toBeGreaterThan(200);
});

it("shows the surroundings of a single place", () => {
  const [near, far] = [
    frameOf([placeAt([52, 4])], undefined, true, 300, 200),
    frameOf([placeAt([52, 4])], undefined, false, 300, 200),
  ];
  expect(near.scale).toBe(256 * 2 ** 14);
  expect(far.scale).toBe(256 * 2 ** 6);
});

it("covers the drawing with pictures, also across the edge of the world", () => {
  const frame = { scale: 512, x: 0.9, y: 0.4 };
  const tiles = tilesOf("https://tiles.example.com/{z}/{x}/{y}{r}.png", frame, 200, 100);
  expect(tiles.map(({ href }) => href)).toEqual([
    "https://tiles.example.com/1/1/0.png",
    "https://tiles.example.com/1/0/0.png",
    "https://tiles.example.com/1/1/1.png",
    "https://tiles.example.com/1/0/1.png",
  ]);
  expect(Math.min(...tiles.map(({ left }) => left))).toBeLessThanOrEqual(0);
  expect(Math.max(...tiles.map(({ left, size }) => left + size))).toBeGreaterThanOrEqual(200);
});

it("has outlines in a picture if the server of the streets allows no copies, and says so", async () => {
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(400);
  const asked: (string | null)[] = [];
  vi.stubGlobal(
    "Image",
    class {
      crossOrigin: string | null = null;
      onerror = () => undefined;
      set src(_: string) {
        asked.push(this.crossOrigin);
        queueMicrotask(() => {
          this.onerror();
        });
      }
    },
  );
  const chart = {
    type: "map",
    places: cities.map((place) => ({ ...place, group: { key: "", color: 1 } })),
  } as unknown as MapChart;
  const { container } = render(
    <PaperContext value={{ kind: "picture", height: 300, rows: 0 }}>
      <MapBackgroundContext
        value={() => Promise.resolve({ url: "/streets/{z}/{x}/{y}.png", makers: [{ text: "Streets of Example" }] })}
      >
        <PaperMap chart={chart} hidden={new Set()} label="Shops" />
      </MapBackgroundContext>
    </PaperContext>,
  );
  await waitFor(() => {
    expect(container.textContent).toBe("Natural Earth");
  });
  await waitFor(() => {
    expect(container.querySelector("[data-waiting]")).toBeNull();
  });
  expect(asked).toEqual(["anonymous"]);
  expect(container.querySelectorAll("image")).toHaveLength(0);
  expect(container.querySelectorAll("path").length).toBeGreaterThan(0);
  expect(container.querySelectorAll("circle")).toHaveLength(3);
});
