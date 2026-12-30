import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it, vi } from "vitest";

import { AppShell } from "./AppShell";
import { letterOf, navigationFor, type Role } from "./navigation";

afterEach(() => {
  delete document.documentElement.dataset.theme;
  localStorage.clear();
});

function show(role: Role) {
  render(
    <MemoryRouter initialEntries={["/questions/7"]}>
      <AppShell
        user={{ name: "Ada", email: "ada@example.com", role }}
        create={role === "viewer" ? [] : [{ label: "Question", onSelect: vi.fn() }]}
        onOpenAccount={vi.fn()}
        onSignOut={vi.fn()}
      >
        Content
      </AppShell>
    </MemoryRouter>,
  );
  return within(screen.getByRole("navigation", { name: "Main" })).getAllByRole("link");
}

it.each<[Role, string[]]>([
  ["viewer", ["Dashboards", "Questions", "Library", "Alerts", "Reports", "Event markers"]],
  [
    "editor",
    ["Dashboards", "Questions", "Library", "Alerts", "Reports", "Event markers", "Lookup tables", "Connections"],
  ],
  [
    "administrator",
    [
      "Dashboards",
      "Questions",
      "Library",
      "Alerts",
      "Reports",
      "Event markers",
      "Lookup tables",
      "Connections",
      "Users",
      "Activity",
      "Settings",
    ],
  ],
])("shows a %s what the role can use", (role, labels) => {
  expect(show(role).map((link) => link.textContent)).toEqual(labels);
});

it("offers to create only if there is something to create", () => {
  show("viewer");
  expect(screen.queryByRole("button", { name: "Create" })).toBeNull();
  cleanup();
  show("editor");
  expect(screen.getByRole("button", { name: "Create" })).toBeDefined();
});

it("marks the current section", () => {
  expect(show("viewer").map((link) => link.getAttribute("aria-current"))).toEqual([
    null,
    "page",
    null,
    null,
    null,
    null,
  ]);
});

it("gives each page a key of its own", () => {
  const letters = navigationFor("administrator").map(letterOf);
  expect(new Set(letters).size).toBe(letters.length);
});

it("switches the theme and remembers it", () => {
  show("viewer");
  fireEvent.click(screen.getByRole("button", { name: /^Account/ }));
  fireEvent.click(screen.getByRole("menuitemradio", { name: "Dark" }));
  expect(document.documentElement.dataset.theme).toBe("dark");
  expect(localStorage.getItem("plotgres.theme")).toBe("dark");
  fireEvent.click(screen.getByRole("menuitemradio", { name: "Same as system" }));
  expect(document.documentElement.dataset.theme).toBeUndefined();
  expect(localStorage.getItem("plotgres.theme")).toBeNull();
});

it("has all pages again as soon as somebody stops to see it as another person with the same role", () => {
  const shell = (look?: { role: Role }) => (
    <MemoryRouter>
      <AppShell
        user={{ name: "Ada", email: "ada@example.com", role: "editor", ...(look && { look }) }}
        create={[]}
        onOpenAccount={vi.fn()}
        onSignOut={vi.fn()}
      >
        Content
      </AppShell>
    </MemoryRouter>
  );
  const pages = () => within(screen.getByRole("navigation", { name: "Main" })).getAllByRole("link").length;
  const { rerender } = render(shell({ role: "editor" }));
  expect(pages()).toBe(3);
  rerender(shell());
  expect(pages()).toBe(navigationFor("editor").length);
});
