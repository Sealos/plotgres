import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import type { Identity, UserAccount, UserConnection } from "../api/types";
import { routes } from "../routes";
import { serve } from "../test/server";
import { deciding } from "../groups/ofUser";

afterEach(cleanup);

const bo: UserAccount = {
  id: "2",
  name: "Bo",
  email: "bo@example.com",
  role: "viewer",
  active: true,
  has_password: true,
  last_sign_in_at: null,
  has_identity: true,
  connected_providers: ["Example Inc."],
  connect_by_email: false,
  can_allow_email: false,
  role_groups: [{ provider: "oidc", group: "Readers" }],
  role_by_hand: "editor",
  role_held: null,
  group_account: null,
};
const identity: Identity = {
  id: "i1",
  provider: "Example Inc.",
  issuer: "https://a",
  created_at: "2026-01-01T00:00:00Z",
  last_used_at: null,
  groups_read_at: "2026-01-01T00:00:00Z",
  group_count: 3,
  groups_problem: null,
};

function open(
  path: string,
  user: Partial<UserAccount> = {},
  changes: Partial<Identity> = {},
  connections: readonly UserConnection[] = [],
) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/sign-in": () => Response.json({ password: true, providers: [{ id: "oidc", name: "Example Inc." }] }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/users": () => Response.json({ users: [{ ...bo, ...user }] }),
    "GET /api/users/2/identities": () => Response.json({ identities: [{ ...identity, ...changes }] }),
    "GET /api/users/2/connections": () => Response.json({ connections }),
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
  return server;
}

it("says why the role cannot be changed", async () => {
  open("/users/2");
  expect(
    await screen.findByText(
      /It comes from the group “Readers” at Example Inc\., so it cannot be changed here\. It lasts until they sign in there without the group\..*The role by hand is Editor\./,
    ),
  ).toBeDefined();
  expect(screen.getByLabelText<HTMLSelectElement>("Role").disabled).toBe(true);
  expect((await screen.findByRole("table", { name: "Connected providers" })).textContent).toContain("3 groups");
});

it("says that any other sign-in ends a higher role", async () => {
  open("/users/2", { role: "editor", role_by_hand: "viewer" });
  expect(
    await screen.findByText(
      /It lasts until they sign in without the group, or in another way, such as with a password\./,
    ),
  ).toBeDefined();
});

it.each([
  ["last_administrator", /nobody else can sign in as one/],
  ["oidc", /A group at Example Inc\. gave this role, and has not been confirmed since/],
])("lets a role be chosen that stays because of %s", async (held, text) => {
  open("/users/2", { role_groups: [], role_held: held });
  expect(await screen.findByText(text)).toBeDefined();
  expect(screen.getByLabelText<HTMLSelectElement>("Role").disabled).toBe(false);
});

it("says that no sign-in ends a role whose groups are not read any more", async () => {
  open("/users/2", { role_groups: [], role_held: "oidc", role_held_for_good: true });
  expect(
    await screen.findByText(
      /No sign-in ends it\. It stays until you give them another role, or remove the group from the list of groups\./,
    ),
  ).toBeDefined();
  expect(screen.queryByText(/until they sign in there again/)).toBeNull();
});

it("tells apart who left the last group and who was deactivated", async () => {
  open(
    "/users/2",
    { active: false, group_account: "ended", role_by_hand: null, role_groups: [] },
    { groups_problem: "not_answered" },
  );
  expect(await screen.findByText("In no group")).toBeDefined();
  expect(screen.getByRole("button", { name: "Deactivate" })).toBeDefined();
  expect(await screen.findByText(/Not read at the last sign-in: it did not answer/)).toBeDefined();
});

it("shows where the access to each connection comes from", async () => {
  const group = (name: string, access: "view" | "sql") => ({ id: name, provider: "oidc", group: name, access });
  open("/users/2/access", { role: "editor" }, {}, [
    {
      id: "a",
      name: "Shop",
      default_access: "none",
      grant: null,
      groups: [group("Analysts", "sql"), group("Readers", "view")],
      access: "sql",
    },
    {
      id: "b",
      name: "Stock",
      default_access: "none",
      grant: "explore",
      groups: [group("Readers", "view")],
      access: "explore",
    },
  ]);
  const table = within(await screen.findByRole("table", { name: "What Bo can use" }));
  // Once in a column of its own, and once below the access, for phones.
  expect(await table.findAllByText(/Group “Analysts” at Example Inc\./)).toHaveLength(2);
  expect(table.getByRole("row", { name: /^Shop/ }).textContent).toContain("Default: None");
  expect(table.getByRole("row", { name: /^Stock/ }).textContent).toContain("Override");
  expect(table.getByRole("row", { name: /^Stock/ }).textContent).not.toContain("Readers");
});

it("credits no group that changes nothing for a viewer", async () => {
  const group = (name: string, access: "view" | "sql") => ({ id: name, provider: "oidc", group: name, access });
  open("/users/2/access", { role: "viewer" }, {}, [
    { id: "a", name: "Shop", default_access: "view", grant: null, groups: [group("Analysts", "sql")], access: "view" },
    {
      id: "b",
      name: "Stock",
      default_access: "none",
      grant: null,
      groups: [group("Analysts", "sql"), group("Readers", "view")],
      access: "view",
    },
  ]);
  const table = within(await screen.findByRole("table", { name: "What Bo can use" }));
  expect(table.getByRole("row", { name: /^Shop/ }).textContent).not.toContain("Analysts");
  expect(table.getByRole("row", { name: /^Stock/ }).textContent).toMatch(/Analysts.*Readers/);
});

it("does not say how many groups there are if nobody knows", async () => {
  open("/users/2", {}, { group_count: null });
  const table = await screen.findByRole("table", { name: "Connected providers" });
  expect(table.textContent).toContain("Too many groups to count");
  expect(table.textContent).not.toContain("0 groups");
});

it("shows the role that is left after the provider was disconnected", async () => {
  const server = open("/users/2", { role: "viewer", role_by_hand: "editor" });
  await screen.findByRole("table", { name: "Connected providers" });
  const field = () => screen.getByLabelText<HTMLSelectElement>("Role");
  expect(field().value).toBe("viewer");
  server.routes["DELETE /api/users/2/identities/i1"] = () => new Response(null, { status: 204 });
  server.routes["GET /api/users"] = () =>
    Response.json({ users: [{ ...bo, role: "editor", role_by_hand: null, role_groups: [], connected_providers: [] }] });
  fireEvent.click(screen.getByRole("button", { name: "Disconnect Example Inc." }));
  fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Disconnect" }));
  await waitFor(() => {
    expect(field().disabled).toBe(false);
  });
  expect(field().value).toBe("editor");
});

it("finds the groups that decide", () => {
  const of = (access: "view" | "explore" | "sql") => ({ id: access, provider: "oidc", group: access, access });
  expect(deciding([of("view"), of("explore"), of("explore")], "view", "editor")).toHaveLength(2);
  expect(deciding([of("view")], "view", "editor")).toEqual([]);
  expect(deciding([], "none", "editor")).toEqual([]);
});
