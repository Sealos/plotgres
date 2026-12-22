import { fireEvent, render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it, vi } from "vitest";

import { AppShell } from "./AppShell";
import type { Role } from "./navigation";

afterEach(() => {
  delete document.documentElement.dataset.theme;
  localStorage.clear();
});

function show(role: Role) {
  render(
    <MemoryRouter initialEntries={["/questions/7"]}>
      <AppShell
        user={{ name: "Ada", email: "ada@example.com", role }}
        onChangePassword={vi.fn()}
        onSignOut={vi.fn()}
      >
        Content
      </AppShell>
    </MemoryRouter>,
  );
  return within(screen.getByRole("navigation", { name: "Main" })).getAllByRole("link");
}

it.each<[Role, string[]]>([
  ["viewer", ["Dashboards", "Questions"]],
  ["editor", ["Dashboards", "Questions", "Connections"]],
  ["administrator", ["Dashboards", "Questions", "Connections", "Administration"]],
])("shows a %s what the role can use", (role, labels) => {
  expect(show(role).map((link) => link.textContent)).toEqual(labels);
});

it("marks the current section", () => {
  expect(show("viewer").map((link) => link.getAttribute("aria-current"))).toEqual([null, "page"]);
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
