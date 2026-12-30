import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { AppShell } from "./AppShell";

let widest = true;
vi.mock("../ui/useWide", () => ({ useWide: () => true, useVeryWide: () => widest, useWidest: () => widest }));

beforeEach(() => {
  localStorage.clear();
  widest = true;
});

const shell = (id: string) => (
  <MemoryRouter>
    <AppShell
      user={{ id, name: "Ada", email: "ada@example.com", role: "viewer" }}
      create={[]}
      onOpenAccount={vi.fn()}
      onSignOut={vi.fn()}
    >
      Content
    </AppShell>
  </MemoryRouter>
);

it("has words beside the icons on wide screens, until the person hides them", () => {
  const { container, rerender } = render(shell("u1"));
  const hasWords = () => container.querySelector("[data-words]") !== null;
  expect(hasWords()).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Collapse sidebar" }));
  expect(hasWords()).toBe(false);
  // Somebody else at the same browser has their own choice.
  rerender(shell("u2"));
  expect(hasWords()).toBe(true);
  rerender(shell("u1"));
  expect(hasWords()).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Expand sidebar" }));
  expect(hasWords()).toBe(true);
});

it("has only icons in a narrower window, until the person asks for the words, which then stay", () => {
  widest = false;
  const { container, unmount } = render(shell("u1"));
  const hasWords = () => container.querySelector("[data-words]") !== null;
  expect(hasWords()).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Expand sidebar" }));
  expect(hasWords()).toBe(true);
  unmount();
  render(shell("u1"));
  expect(screen.getByRole("button", { name: "Collapse sidebar" })).toBeDefined();
});
