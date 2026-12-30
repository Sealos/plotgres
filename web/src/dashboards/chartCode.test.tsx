import { cleanup, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it, vi } from "vitest";

import type { Card, Dashboard } from "../api/types";
import type { VisualizationType } from "../charts/kinds";
import { topFolder } from "../app/folders";
import { routes } from "../routes";
import { testQuestion } from "../test/api";
import { serve } from "../test/server";

const loaded = vi.hoisted(() => [] as string[]);
vi.mock("../charts/ChartCanvas", () => {
  loaded.push("canvas");
  return { default: () => null };
});
vi.mock("../charts/MapCanvas", () => {
  loaded.push("map");
  return { default: () => null };
});

/** Opens a dashboard whose cards have no rows yet. */
async function open(...types: VisualizationType[]) {
  const cards = types.map((type, index): Card => ({
    x: 0,
    y: index * 4,
    width: 6,
    height: 4,
    id: `c${String(index)}`,
    kind: "question",
    status: "ready",
    title: "",
    question: testQuestion({
      id: `q${String(index)}`,
      name: type,
      visualization: { ...testQuestion().visualization, type },
    }),
  }));
  const dashboard: Dashboard = {
    id: "d1",
    name: "Sales",
    description: "",
    refresh_seconds: null,
    version: 1,
    created_by: { id: "u1", name: "Ada" },
    folder_id: topFolder,
    owner: { id: "u1", name: "Ada" },
    tags: [],
    updated_at: "2026-01-31T12:00:00Z",
    filters: [],
    cards,
  };
  const { sent } = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "viewer" }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    ...Object.fromEntries(
      cards.map(({ id }) => [`POST /api/dashboards/d1/cards/${id}/run`, () => new Promise<Response>(() => undefined)]),
    ),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: ["/dashboards/d1"] })} />);
  await screen.findByRole("region", { name: types[0] ?? "" });
  await waitFor(() => {
    expect(sent("POST /api/dashboards/d1/cards/c0/run")).toHaveLength(1);
  });
}

// One test, because code stays once it is loaded.
it("loads the code that the charts of a dashboard need before their rows are there, and no other", async () => {
  // Whether bars need any is known only with their rows.
  await open("table", "kpi", "pivot", "bar");
  // Until whatever began to load is there, such as code that these kinds do not need.
  await vi.dynamicImportSettled();
  expect(loaded).toEqual([]);
  cleanup();
  await open("line", "table");
  await waitFor(() => {
    expect(loaded).toEqual(["canvas"]);
  });
  cleanup();
  await open("map");
  await waitFor(() => {
    expect(loaded).toEqual(["canvas", "map"]);
  });
});
