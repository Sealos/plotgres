import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it, vi } from "vitest";

import { ApiError } from "../api/errors";
import { routes } from "../routes";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { GroupDialog } from "./GroupDialog";
import { type GroupMapping, type GroupProvider, type GroupSettings, sessionOptions } from "./groups";

afterEach(cleanup);

const provider: GroupProvider = {
  id: "oidc",
  name: "Example Inc.",
  source: "groups",
  identifiers: false,
  administrators: false,
};
const writers: GroupMapping = {
  id: "g1",
  provider: "oidc",
  group: "<b>Writers</b>",
  role: "editor",
  role_from_environment: false,
  members: 1,
  access: [{ connection_id: "c1", name: "Shop", access: "sql" }],
};
const bo = { id: "2", name: "Bo", email: "bo@example.com", role: "viewer", active: true };
const readers: GroupMapping = {
  id: "g2",
  provider: "oidc",
  group: "Readers",
  role: "viewer",
  role_from_environment: true,
  members: 0,
  access: [],
};

function open(path: string, changes: Partial<GroupSettings> = {}) {
  const answer: GroupSettings = {
    providers: [provider],
    groups: [writers, readers],
    session_hours: 8,
    unread: [],
    kept: [],
    ...changes,
  };
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/slack": () => Response.json({ settings: null }),
    "GET /api/sign-in/settings": () => Response.json({ password: true, providers: [] }),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
    "GET /api/connections": () =>
      Response.json({
        connections: [
          { id: "c1", name: "Shop", access: "sql" },
          { id: "c2", name: "Stock", access: "sql" },
        ],
      }),
    "GET /api/groups": () => Response.json(answer),
    "GET /api/groups/g1": () => Response.json({ ...answer.groups[0], people: [bo] }),
    "GET /api/groups/g2": () => Response.json({ ...readers, people: [] }),
    "GET /api/people-groups": () => Response.json({ groups: [] }),
    "POST /api/groups": () => Response.json(writers, { status: 201 }),
    "PUT /api/groups/g1": () => Response.json(writers),
    "PUT /api/groups/g2": () => Response.json(readers),
    "DELETE /api/groups/g1": () => new Response(null, { status: 204 }),
    "PUT /api/group-settings": () => new Response(null, { status: 204 }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
  return server;
}
const list = "/users/groups";
const page = (id: string) => `/users/groups/provider/${id}`;
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const choose = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};

it("shows what groups give, with their names as text", async () => {
  open(list);
  const table = within(await screen.findByRole("table", { name: "Groups" }));
  const row = await table.findByRole("row", { name: /<b>Writers<\/b>/ });
  expect(row.textContent).toContain("Editor, SQL on Shop");
  expect(row.textContent).toContain("Example Inc., 1 person");
  expect(within(row).getByRole("link").getAttribute("href")).toBe(page("g1"));
});

it("says who is in a group, and that only the provider can change it", async () => {
  open(page("g1"));
  const people = within(await screen.findByRole("table", { name: "People in this group" }));
  expect(people.getByRole("link", { name: "Bo" }).getAttribute("href")).toBe("/users/2/access");
  expect(people.queryByRole("button")).toBeNull();
  expect(screen.getByText(/Example Inc\. decides who is in this group, so it cannot be changed here\./)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Add people" })).toBeNull();
});

it("does not remove a group whose role the server gives", async () => {
  open(page("g2"));
  expect(await screen.findByText(/which an environment variable of the server sets/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Remove" })).toBeNull();
});

it("names those whose groups are not as they should be", async () => {
  open("/settings", { unread: [{ id: "2", name: "Bo" }], kept: [{ id: "1", name: "Ada" }] });
  expect((await screen.findByText(/could not be read at the last sign-in/)).textContent).toContain("Bo");
  expect(screen.getByText(/would not be administrator any more/).textContent).toContain("Ada");
});

it("adds a group exactly as it was entered", async () => {
  const server = open(list);
  await screen.findByRole("table", { name: "Groups" });
  fireEvent.click(await screen.findByRole("menuitem", { name: "Use a group of Example Inc.", hidden: true }));
  // Without the setting, no group can make administrators.
  expect(within(await screen.findByLabelText("Role")).queryByRole("option", { name: /^Administrator/ })).toBeNull();
  await screen.findByLabelText("Stock");
  press("Add group");
  expect(await screen.findByText("Enter the group.")).toBeDefined();
  fireEvent.input(screen.getByLabelText("Group"), { target: { value: "cn=Data Team,ou=a" } });
  choose("Stock", "view");
  press("Add group");
  await waitFor(() => {
    expect(server.sent("POST /api/groups")).toEqual([
      { provider: "oidc", group: "cn=Data Team,ou=a", role: null, access: [{ connection_id: "c2", access: "view" }] },
    ]);
  });
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("changes only the access of a group whose role the server gives", async () => {
  const server = open(page("g2"));
  fireEvent.click(await screen.findByRole("button", { name: "Change what it gives" }));
  await screen.findByLabelText("Shop");
  expect(screen.getByLabelText<HTMLSelectElement>("Role").disabled).toBe(true);
  choose("Shop", "view");
  press("Save");
  await waitFor(() => {
    expect(server.sent("PUT /api/groups/g2")).toEqual([
      { role: "viewer", access: [{ connection_id: "c1", access: "view" }] },
    ]);
  });
});

// Saving replaces the whole access, so an empty list would take all of it away.
it("does not change a group before the connections are there", async () => {
  const server = open(page("g1"));
  let answer: (response: Response) => void = () => undefined;
  server.routes["GET /api/connections"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  fireEvent.click(await screen.findByRole("button", { name: "Change what it gives" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText("Loading the connections")).toBeDefined();
  expect(dialog.queryByRole("button", { name: "Save" })).toBeNull();

  answer(Response.json({ error: { code: "internal", message: "It did not work." } }, { status: 500 }));
  expect(await dialog.findByText("It did not work.")).toBeDefined();
  expect(dialog.queryByRole("button", { name: "Save" })).toBeNull();

  server.routes["GET /api/connections"] = () =>
    Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] });
  fireEvent.click(dialog.getByRole("button", { name: "Try again" }));
  expect((await dialog.findByLabelText<HTMLSelectElement>("Shop")).value).toBe("sql");
  press("Save");
  await waitFor(() => {
    expect(server.sent("PUT /api/groups/g1")).toEqual([
      { role: "editor", access: [{ connection_id: "c1", access: "sql" }] },
    ]);
  });
});

it("does not save with an old list after loading it again failed", () => {
  const connections = {
    data: { connections: [] },
    error: new ApiError("internal", "It did not work.", { status: 500 }),
    loading: false,
    reload: vi.fn(),
    replace: vi.fn(),
    fail: vi.fn(),
  };
  render(
    <SessionContext value={testSession()}>
      <ToastProvider>
        <GroupDialog
          open
          mapping={writers}
          providers={[provider]}
          connections={connections}
          onClose={vi.fn()}
          onSaved={vi.fn()}
        />
      </ToastProvider>
    </SessionContext>,
  );
  expect(screen.getByText("It did not work.")).toBeDefined();
  expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
});

it("keeps the access to a connection that is newer than the list", async () => {
  const server = open(page("g1"), {
    groups: [{ ...writers, access: [...writers.access, { connection_id: "c9", name: "New", access: "view" }] }],
  });
  fireEvent.click(await screen.findByRole("button", { name: "Change what it gives" }));
  expect((await screen.findByLabelText<HTMLSelectElement>("New")).value).toBe("view");
  press("Save");
  await waitFor(() => {
    expect(server.sent("PUT /api/groups/g1")).toEqual([
      {
        role: "editor",
        access: [
          { connection_id: "c1", access: "sql" },
          { connection_id: "c9", access: "view" },
        ],
      },
    ]);
  });
});

it.each([
  [null, /what they had stays, without a time limit/],
  [
    8,
    /what they had stays until the time below is over\. Only their alerts, reports and public links go on after it\./,
  ],
])("says how long unknown groups stay with a time of %s", async (hours, text) => {
  open("/settings", { session_hours: hours, unread: [{ id: "2", name: "Bo" }] });
  expect((await screen.findByText(/could not be read at the last sign-in/)).textContent).toMatch(text);
});

it("says why a group cannot be removed", async () => {
  const server = open(page("g1"));
  fireEvent.click(await screen.findByRole("button", { name: "Remove" }));
  server.routes["DELETE /api/groups/g1"] = () =>
    Response.json(
      { error: { code: "last_administrator", message: "No other administrator can sign in." } },
      { status: 409 },
    );
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Remove" }));
  expect(await screen.findByText("No other administrator can sign in.")).toBeDefined();
});

it("sets and removes the time", async () => {
  const server = open("/settings");
  const label = "Require people in these groups to sign in again";
  await screen.findByLabelText(label);
  expect(screen.getByLabelText<HTMLSelectElement>(label).value).toBe("8");
  choose(label, "24");
  press("Save the time");
  await waitFor(() => {
    expect(server.sent("PUT /api/group-settings")).toEqual([{ session_hours: 24 }]);
  });
  choose(label, "");
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Save the time" }).getAttribute("aria-disabled")).not.toBe("true");
  });
  press("Save the time");
  await waitFor(() => {
    expect(server.sent("PUT /api/group-settings")).toEqual([{ session_hours: 24 }, { session_hours: null }]);
  });
});

it("offers a time that was set elsewhere", () => {
  expect(sessionOptions(5).map(({ label }) => label)).toContain("After 5 hours");
  expect(sessionOptions(null)).toHaveLength(8);
});

it("says how to read groups if none are", async () => {
  open("/settings", { providers: [], groups: [] });
  expect(await screen.findByText(/No groups are read/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Save the time" })).toBeNull();
});
