import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it } from "vitest";

import type { AccessLevel } from "../api/types";
import { routes } from "../routes";
import { serve } from "../test/server";
import { justMade } from "./NextSteps";

beforeEach(() => { localStorage.clear(); });

function open(access: AccessLevel, state?: unknown) {
  const connection = { id: "c1", name: "Shop", access: "sql", host: "db", port: 5432, database: "shop", username: "reader", default_access: access, has_password: true };
  serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/connections": () => Response.json({ connections: [connection] }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [{ pathname: "/connections", state }] })} />);
  return screen.findByRole("table", { name: "Connections" });
}

it("leads on from a new connection, and says that nobody else can use it yet", async () => {
  await open("none", justMade("c1"));
  const heading = screen.getByRole("heading", { name: "Shop is connected" });
  // The focus moves right after the page is drawn.
  await waitFor(() => { expect(document.activeElement).toBe(heading); });
  expect(screen.getByText(/^Only administrators can use it so far/)).toBeDefined();
  expect(screen.getByRole("link", { name: "Ask a question" }).getAttribute("href")).toBe("/questions/build?connection=c1");
  expect(screen.getByRole("link", { name: "Give people access" }).getAttribute("href")).toBe("/connections/c1/access");
  fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
  expect(screen.queryByRole("heading", { name: "Shop is connected" })).toBeNull();
});

it("does not say that nobody can use one that everyone can", async () => {
  await open("view", justMade("c1"));
  expect(screen.getByText("Everyone can open the questions that are saved on it.")).toBeDefined();
});

it.each([undefined, justMade("c2"), "something else"])("says nothing otherwise, as with %j", async (state) => {
  await open("none", state);
  expect(screen.queryByText(/is connected$/)).toBeNull();
});
