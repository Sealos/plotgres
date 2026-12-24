import { render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { serve } from "../test/server";
import { askOnce, MapBackgroundContext, readMakers } from "./mapBackground";
import MapCanvas from "./MapCanvas";
import type { MapChart } from "./mapModel";

const chart: MapChart = { type: "map", places: [], series: [], describe: () => [] };
const show = () => <MapCanvas chart={chart} hidden={new Set()} label="Stores" />;

it("puts something between the makers of the pictures", async () => {
  const makers = readMakers("© A https://a.example, © B https://b.example, C");
  render(<MapBackgroundContext value={() => Promise.resolve({ url: "/tiles/{z}/{x}/{y}.png", makers })}>{show()}</MapBackgroundContext>);
  const last = await screen.findByRole("link", { name: "© B" });
  expect(last.closest("p")?.textContent).toBe("Leaflet, © A, © B, C");
});

it("asks for the pictures with the session, and names Natural Earth if there are none", async () => {
  const { sent } = serve({ "GET /api/map": () => Response.json({ tiles_url: "", attribution: "" }) });
  render(<>{show()}{show()}</>);
  await waitFor(() => { expect(screen.getAllByRole("link", { name: "Natural Earth" })).toHaveLength(2); });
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
