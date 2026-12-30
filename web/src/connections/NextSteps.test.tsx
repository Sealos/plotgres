import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it } from "vitest";

import type { AccessLevel } from "../api/types";
import { routes } from "../routes";
import { serve } from "../test/server";
import { justMade } from "./NextSteps";

beforeEach(() => {
  localStorage.clear();
});

function open(access: AccessLevel, path = "/connections", state?: unknown, works = true) {
  const connection = {
    id: "c1",
    name: "Shop",
    access: "sql",
    host: "db",
    port: 5432,
    database: "shop",
    username: "reader",
    default_access: access,
    has_password: true,
  };
  serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/connections": () => Response.json({ connections: [connection] }),
    "GET /api/sql-help": () => Response.json({ settings: null }),
    "POST /api/connections": () => Response.json(connection, { status: 201 }),
    "POST /api/connections/test": () =>
      works
        ? Response.json({ server_version: "18.1", warnings: [] })
        : Response.json({ error: { code: "connection_failed", message: "Nothing answers there." } }, { status: 422 }),
  });
  const router = createMemoryRouter(routes, { initialEntries: [{ pathname: path, state }] });
  render(<RouterProvider router={router} />);
  return router;
}
const table = () => screen.findByRole("table", { name: "Connections" });

it("leads on from a new connection that works", async () => {
  open("none", "/connections", justMade("c1", "works"));
  await table();
  const heading = screen.getByRole("heading", { name: "Shop is connected" });
  // The focus moves right after the page is drawn.
  await waitFor(() => {
    expect(document.activeElement).toBe(heading);
  });
  expect(screen.getByRole("link", { name: "Ask a question" }).getAttribute("href")).toBe(
    "/questions/build?connection=c1",
  );
  expect(screen.getByRole("link", { name: "Give people access" }).getAttribute("href")).toBe("/connections/c1/access");
  fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
  expect(screen.queryByRole("heading", { name: "Shop is connected" })).toBeNull();
});

it.each<[AccessLevel, RegExp]>([
  ["none", /only administrators and people you give access to can use it\.$/],
  ["view", /everyone can see the results of shared questions on it\.$/],
  ["explore", /editors can also build their own\.$/],
  ["sql", /editors can also build their own and write SQL\.$/],
])(
  "says what the default access %s means, which stays true after somebody got access and came back",
  async (access, means) => {
    const router = open(access, "/connections", justMade("c1", "works"));
    await table();
    expect(screen.getByText(means)).toBeDefined();
    await act(() => router.navigate("/connections/c1/access"));
    await act(() => router.navigate(-1));
    await table();
    expect(screen.getByText(means)).toBeDefined();
    expect(screen.queryByText(/so far/)).toBeNull();
  },
);

it.each([undefined, justMade("c2", "works"), { made: "c1" }, "something else"])(
  "says nothing otherwise, as with %j",
  async (state) => {
    open("none", "/connections", state);
    await table();
    expect(screen.queryByRole("button", { name: "Dismiss" })).toBeNull();
  },
);

it.each<[string, { test: boolean; works: boolean; changes: boolean }, string, string | undefined]>([
  ["was tested", { test: true, works: true, changes: false }, "Shop is connected", undefined],
  [
    "was not tested",
    { test: false, works: true, changes: false },
    "Shop was saved",
    "It was not tested with these settings before it was saved.",
  ],
  [
    "failed its test",
    { test: true, works: false, changes: false },
    "Shop was saved",
    "Its test failed before it was saved.",
  ],
  [
    "was changed after its test",
    { test: true, works: true, changes: true },
    "Shop was saved",
    "It was not tested with these settings before it was saved.",
  ],
])(
  "says that it is connected only after a test of these settings: one that %s",
  async (_, { test, works, changes }, title, note) => {
    open("none", "/connections/new", undefined, works);
    const type = (label: string, value: string) => fireEvent.input(screen.getByLabelText(label), { target: { value } });
    await screen.findByLabelText("Host");
    for (const [label, value] of [
      ["Name", "Shop"],
      ["Host", "db"],
      ["Database", "shop"],
      ["User", "reader"],
    ] as const) {
      type(label, value);
    }
    if (test) {
      fireEvent.click(screen.getByRole("button", { name: "Test connection" }));
      await screen.findByText(works ? "The connection works" : "The connection does not work");
    }
    if (changes) {
      type("Host", "elsewhere");
    }
    fireEvent.click(screen.getByRole("button", { name: "Save connection" }));
    await screen.findByRole("heading", { name: title });
    if (note === undefined) {
      expect(screen.queryByRole("link", { name: "Go to the test" })).toBeNull();
    } else {
      expect(screen.getByText(note)).toBeDefined();
      expect(screen.getByRole("link", { name: "Go to the test" }).getAttribute("href")).toBe("/connections/c1");
    }
    cleanup();
  },
);
