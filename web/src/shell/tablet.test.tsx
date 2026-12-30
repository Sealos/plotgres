import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes } from "../routes";
import { serve } from "../test/server";

// A tablet: more room than a phone has, and less than for a third column.
vi.mock("../ui/useWide", () => ({ useWide: () => true, useVeryWide: () => false, useWidest: () => false }));

const dashboard = {
  id: "d1",
  name: "Sales",
  description: "",
  refresh_seconds: null,
  filters: [],
  version: 1,
  cards: [],
  created_by: { id: "u1", name: "Ada" },
  folder_id: "00000000-0000-4000-8000-000000000001",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
};

beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/dashboards": () =>
      Response.json({
        dashboards: [dashboard, { ...dashboard, id: "d2", name: "Stock", created_by: { id: "u2", name: "Bo" } }],
      }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
  });
});

const open = (path = "/dashboards/d1") =>
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
const list = () => screen.queryByRole("complementary", { name: "List" });

it("begins without the list beside a dashboard, and keeps what somebody chose", async () => {
  const { unmount } = open();
  await screen.findByRole("heading", { level: 1, name: "Sales" });
  expect(list()).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Show the list" }));
  expect(list()).not.toBeNull();
  unmount();
  open();
  await waitFor(() => {
    expect(list()).not.toBeNull();
  });
});

it("has what narrows the list on the page of all dashboards", async () => {
  open("/dashboards");
  await waitFor(() => {
    expect(list()).not.toBeNull();
  });
});

it("has in the menu what the bar may have no room for", async () => {
  open();
  await screen.findByRole("heading", { level: 1, name: "Sales" });
  fireEvent.click(screen.getByRole("button", { name: "More for this dashboard" }));
  expect(screen.getByRole("menuitem", { name: "Share" })).toBeDefined();
  expect(screen.getByRole("menuitem", { name: "Reports" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Reports" })).toBeNull();
});
