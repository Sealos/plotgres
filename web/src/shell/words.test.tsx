import { fireEvent, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { AppShell } from "./AppShell";

vi.mock("../ui/useWide", () => ({ useWide: () => true, useVeryWide: () => true, useWidest: () => true }));

beforeEach(() => { localStorage.clear(); });

it("has words beside the icons on wide screens, until the person hides them", () => {
  const shell = (id: string) => (
    <MemoryRouter>
      <AppShell user={{ id, name: "Ada", email: "ada@example.com", role: "viewer" }} create={[]} onOpenAccount={vi.fn()} onSignOut={vi.fn()}>Content</AppShell>
    </MemoryRouter>
  );
  const { container, rerender } = render(shell("u1"));
  const hasWords = () => container.querySelector("[data-words]") !== null;
  expect(hasWords()).toBe(true);
  fireEvent.click(screen.getByRole("button", { name: "Hide the words" }));
  expect(hasWords()).toBe(false);
  // Somebody else at the same browser has their own choice.
  rerender(shell("u2"));
  expect(hasWords()).toBe(true);
  rerender(shell("u1"));
  expect(hasWords()).toBe(false);
  fireEvent.click(screen.getByRole("button", { name: "Show the words" }));
  expect(hasWords()).toBe(true);
});
