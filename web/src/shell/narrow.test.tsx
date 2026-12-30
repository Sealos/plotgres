import { fireEvent, render, screen, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes } from "../routes";
import { testQuestion } from "../test/api";
import { serve } from "../test/server";
import { setSingleKeys } from "./shortcuts";

// A phone, or a window at 200 %, which can have a keyboard.
vi.mock("../ui/useWide", () => ({ useWide: () => false, useVeryWide: () => false, useWidest: () => false }));

const dashboard = (id: string) => ({
  id,
  name: id === "d1" ? "Sales" : "Stock",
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
});
const served: Parameters<typeof serve>[0] = {
  "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" }),
  "GET /api/connections": () => Response.json({ connections: [] }),
  "GET /api/questions": () => Response.json({ questions: [] }),
  "GET /api/dashboards": () => Response.json({ dashboards: [dashboard("d1"), dashboard("d2")] }),
  "GET /api/dashboards/d1": () => Response.json(dashboard("d1")),
  "GET /api/dashboards/d2": () => Response.json(dashboard("d2")),
};

beforeEach(() => {
  localStorage.clear();
  sessionStorage.setItem("plotgres.open.u1", "/dashboards/d1 /dashboards/d2");
  serve(served);
});

async function open() {
  const router = createMemoryRouter(routes, { initialEntries: ["/dashboards/d1"] });
  render(<RouterProvider router={router} />);
  await screen.findByRole("heading", { level: 1, name: "Sales" });
  return () => router.state.location.pathname;
}

it("has the dialog about the keyboard in its last menu, also while single keys are off", async () => {
  setSingleKeys(false);
  await open();
  fireEvent.click(screen.getByRole("button", { name: "More" }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Keyboard" }));
  const dialog = within(await screen.findByRole("dialog", { name: "Keyboard" }));
  const box = dialog.getByRole<HTMLInputElement>("checkbox", { name: "Keys that work alone" });
  expect(box.checked).toBe(false);
  fireEvent.click(box);
  expect(box.checked).toBe(true);
  // The tabs are not shown here.
  expect(dialog.queryByText("Close the tab")).toBeNull();
});

it("has the button that shares a dashboard, and not a second one in the menu", async () => {
  await open();
  expect(screen.getByRole("button", { name: "Share" })).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "More for this dashboard" }));
  expect(screen.getByRole("menuitem", { name: "Reports" })).toBeDefined();
  expect(screen.queryByRole("menuitem", { name: "Share" })).toBeNull();
});

it("can cancel the queries of a dashboard", async () => {
  const card = {
    id: "a",
    kind: "question",
    status: "ready",
    title: "",
    x: 0,
    y: 0,
    width: 6,
    height: 4,
    mappings: [],
    question: testQuestion(),
  };
  const { routes: answers } = serve(served);
  answers["GET /api/dashboards/d1"] = () => Response.json({ ...dashboard("d1"), cards: [card] });
  answers["POST /api/dashboards/d1/cards/a/run"] = () => new Promise(() => undefined);
  await open();
  fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
  expect(screen.getByText("Cancelled")).toBeDefined();
  expect(document.activeElement).toBe(screen.getByRole("button", { name: "Refresh" }));
});

it("has no keys for tabs that nobody can see", async () => {
  const path = await open();
  for (const key of ["2", "]", "[", "w"]) {
    fireEvent.keyDown(document.body, { key });
    expect(path()).toBe("/dashboards/d1");
  }
  // Other keys still work.
  fireEvent.keyDown(document.body, { key: "?" });
  expect(await screen.findByRole("dialog", { name: "Keyboard" })).toBeDefined();
});
