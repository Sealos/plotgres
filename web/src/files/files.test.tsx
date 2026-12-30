import { cleanup, render, screen, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import { routes } from "../routes";
import type { Role } from "../shell/navigation";
import { serve } from "../test/server";

afterEach(cleanup);

const place = { source: "analytics", repository: "https://git.example.org/analytics", path: "groups/sales.yaml" };
const group = { id: "s", name: "Sales", created_at: "2026-01-01T00:00:00Z", members: 0, access: [], people: [] };
const dashboard = {
  id: "d",
  name: "Numbers",
  description: "",
  refresh_seconds: null,
  hide_events: false,
  version: 1,
  created_by: { id: "1", name: "Ada" },
  folder_id: "f",
  owner: { id: "1", name: "Ada" },
  tags: [],
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  updated_by: null,
  updated_with_token: true,
  favourite: false,
  has_questions: false,
  filters: [],
  tabs: [],
  cards: [],
};

function open(path: string, managed: typeof place | null, role: Role = "administrator") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/people-groups/s": () => Response.json(group),
    "GET /api/dashboards/d": () => Response.json(dashboard),
    "GET /api/files/managed/group/s": () => Response.json({ managed }),
    "GET /api/files/managed/dashboard/d": () => Response.json({ managed }),
  });
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return server;
}

it("says from which file something comes, and that a change does not last", async () => {
  open("/users/groups/s", place);
  const note = await screen.findByRole("note");
  expect(note.textContent).toContain("This group comes from files.");
  expect(note.textContent).toContain("Change groups/sales.yaml of analytics.");
  expect(note.textContent).toContain("are replaced the next time someone applies the files");
  expect(within(note).getByRole("link", { name: "analytics" }).getAttribute("href")).toBe(place.repository);
  // It is no lock.
  expect(screen.getByRole("button", { name: "Rename" }).getAttribute("aria-disabled")).toBeNull();
});

it("names the source if the files have no address", async () => {
  open("/users/groups/s", { ...place, repository: "" });
  const note = await screen.findByRole("note");
  expect(note.textContent).toContain("of the source analytics");
  expect(within(note).queryByRole("link")).toBeNull();
});

it("says nothing about what no file has", async () => {
  const { sent } = open("/users/groups/s", null);
  await screen.findByRole("heading", { name: "People" });
  await expect.poll(() => sent("GET /api/files/managed/group/s").length).toBe(1);
  expect(screen.queryByRole("note")).toBeNull();
});

it("marks a dashboard for whoever may change it", async () => {
  open("/dashboards/d", place, "editor");
  expect(await screen.findByText("From files")).toBeDefined();
  cleanup();
  const { sent } = open("/dashboards/d", place, "viewer");
  await screen.findAllByText("Numbers");
  expect(sent("GET /api/files/managed/dashboard/d")).toEqual([]);
  expect(screen.queryByText("From files")).toBeNull();
});
