import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { serve } from "../test/server";
import { Icon } from "../ui";
import { askOnce, MapBackgroundContext, readMakers } from "./mapBackground";
import MapCanvas from "./MapCanvas";
import { MapMemoryContext, rememberMaps } from "./mapMemory";
import type { MapChart, MapPlace } from "./mapModel";
import { PartContext } from "./part";

const chart: MapChart = {
  type: "map",
  places: [],
  series: [],
  describe: () => [],
  partOf: () => ({ result: resultFromColumns([], []), rows: [], places: [] }),
};
const show = () => <MapCanvas chart={chart} hidden={new Set()} label="Stores" />;

it("puts something between the makers of the pictures", async () => {
  const makers = readMakers("© A https://a.example, © B https://b.example, C");
  render(
    <MapBackgroundContext value={() => Promise.resolve({ url: "/tiles/{z}/{x}/{y}.png", makers })}>
      {show()}
    </MapBackgroundContext>,
  );
  const last = await screen.findByRole("link", { name: "© B" });
  expect(last.closest("p")?.textContent).toBe("Leaflet, © A, © B, C");
});

it("asks for the pictures with the session, and names Natural Earth if there are none", async () => {
  const { sent } = serve({ "GET /api/map": () => Response.json({ tiles_url: "", attribution: "" }) });
  render(
    <>
      {show()}
      {show()}
    </>,
  );
  await waitFor(() => {
    expect(screen.getAllByRole("link", { name: "Natural Earth" })).toHaveLength(2);
  });
  expect(sent("GET /api/map")).toHaveLength(1);
  // The server refuses whoever is not signed in.
  expect(vi.mocked(fetch).mock.calls[0]?.[1]?.credentials).not.toBe("omit");
});

it("asks again after a failure", async () => {
  const ask = vi.fn(() => Promise.resolve(null)).mockRejectedValueOnce(new Error("Gone"));
  const load = askOnce(ask);
  expect([await load(), await load(), await load()]).toEqual([null, null, null]);
  expect(ask).toHaveBeenCalledTimes(2);
});

const placeAt = (latitude: number, longitude: number): MapPlace =>
  ({
    shapes: { points: [[latitude, longitude]], lines: [], areas: [] },
    group: { key: "", label: "", color: 1 },
  }) as unknown as MapPlace;

it("shows what somebody moved it to when it is drawn again, and all places otherwise", async () => {
  // jsdom has no canvas, and here only the view matters.
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
    new Proxy({}, { get: () => () => undefined }) as never,
  );
  const memoryOf = rememberMaps();
  const cities: MapChart = { ...chart, places: [placeAt(52, 4), placeAt(41, 12)] };
  /** What stays of a map in which somebody presses a button. */
  const kept = async (button?: string) => {
    const { unmount } = render(
      <MapMemoryContext value={memoryOf("one")}>
        <MapCanvas chart={cities} hidden={new Set()} label="Stores" />
      </MapMemoryContext>,
    );
    if (button !== undefined) {
      fireEvent.click(screen.getByRole("button", { name: button }));
    }
    await new Promise(requestAnimationFrame); // The zoom begins in the next one.
    unmount();
    return memoryOf("one").read();
  };
  expect(await kept()).toBeUndefined();
  const moved = await kept("Zoom out");
  const again = await kept();
  expect(moved).toBeDefined();
  expect(again?.zoom).toBe(moved?.zoom);
  expect(again?.center[0]).toBeCloseTo(moved?.center[0] ?? 0);
  expect(again?.center[1]).toBeCloseTo(moved?.center[1] ?? 0);
  expect(memoryOf("two").read()).toBeUndefined();
  expect(await kept("Show all places")).toBeUndefined();
});

describe("a map that goes away while it still moves", () => {
  // Leaflet leaves some work to timers and frames, which its remove() does not end. Vitest fails for an error in one of them.
  const cities: MapChart = { ...chart, places: [placeAt(52, 4), placeAt(41, 12)] };
  const frame = () => new Promise(requestAnimationFrame);
  const later = () =>
    new Promise((resolve) => {
      setTimeout(resolve, 400);
    });
  beforeEach(() => {
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
      new Proxy({}, { get: () => () => undefined }) as never,
    );
  });

  it("ends the animation of a zoom", async () => {
    const { unmount } = render(<MapCanvas chart={cities} hidden={new Set()} label="Stores" />);
    fireEvent.click(screen.getByRole("button", { name: "Zoom out" }));
    await frame(); // It has begun, and takes a quarter of a second.
    await frame();
    expect(screen.getByRole("application").querySelector(".leaflet-zoom-anim")).not.toBeNull();
    unmount();
    await later();
  });

  it("forgets a turn of the wheel", async () => {
    const { unmount } = render(<MapCanvas chart={cities} hidden={new Set()} label="Stores" />);
    const map = screen.getByRole("application");
    fireEvent.click(map); // The wheel zooms only then.
    fireEvent.wheel(map, { deltaY: 300 });
    unmount();
    await later();
  });

  it("draws nothing more", async () => {
    const { unmount } = render(<MapCanvas chart={cities} hidden={new Set()} label="Stores" />);
    unmount();
    await frame();
  });
});

it("covers the seams between the pictures only where these are stretched", () => {
  const memory = rememberMaps()("one");
  const isStretched = (zoom: number) => {
    memory.keep({ center: [52, 4], zoom });
    const { unmount } = render(<MapMemoryContext value={memory}>{show()}</MapMemoryContext>);
    const answer = screen.getByRole("application").hasAttribute("data-stretched");
    unmount();
    return answer;
  };
  expect([5, 5.25, 5.75, 6].map(isStretched)).toEqual([false, true, true, false]);
});

it("does not look like the full screen where it shows all places", () => {
  render(show());
  const pathOf = (element: Element) => element.querySelector("path")?.getAttribute("d");
  const { container } = render(<Icon name="expand" />);
  expect(pathOf(screen.getByRole("button", { name: "Show all places" }))).not.toBe(pathOf(container));
});

it("goes on from the details of a place, and not from pressing the map", async () => {
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(
    new Proxy({}, { get: () => () => undefined }) as never,
  );
  const result = resultFromColumns([{ name: "city", type: "text" }], [["Rome", "Oslo"]]);
  const cities: MapChart = {
    ...chart,
    places: [placeAt(41, 12), placeAt(60, 11)].map((place, row) => ({ ...place, row })),
    describe: ({ row }) => [{ label: "City", value: result.value(row, 0) ?? "" }],
    partOf: ({ row }) => ({ result, rows: [row], places: [] }),
  };
  const choose = vi.fn();
  render(
    <MapBackgroundContext value={() => Promise.resolve(null)}>
      <PartContext value={{ choose, action: "Drill down", isChosen: true }}>
        <MapCanvas chart={cities} hidden={new Set()} label="Cities" />
      </PartContext>
    </MapBackgroundContext>,
  );
  expect(screen.queryByRole("button", { name: "Drill down" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Go through the places" }));
  fireEvent.click(await screen.findByRole("button", { name: "Drill down" }));
  expect(choose.mock.calls[0]?.[0]).toEqual({ result, rows: [0], places: [], label: "Rome" });
});
