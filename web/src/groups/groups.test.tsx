import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it } from "vitest";

import type { Role } from "../shell/navigation";
import { routes } from "../routes";
import { serve } from "../test/server";

afterEach(cleanup);

const person = (id: string, name: string, role: Role = "editor") => ({
  id,
  name,
  email: `${name.toLowerCase()}@example.com`,
  role,
  active: true,
});
const user = (id: string, name: string, role: Role = "editor") => ({
  ...person(id, name, role),
  has_password: true,
  last_sign_in_at: null,
  has_identity: false,
  connected_providers: [],
  connect_by_email: true,
  can_allow_email: false,
});
const sales = {
  id: "s",
  name: "Sales",
  created_at: "2026-01-01T00:00:00Z",
  members: 1,
  access: [{ connection_id: "c1", name: "Shop", access: "explore" }],
};
const done = () => new Response(null, { status: 204 });

function open(path: string) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role: "administrator" }),
    "GET /api/sign-in": () => Response.json({ password: true, providers: [{ id: "oidc", name: "Example Inc." }] }),
    "GET /api/email": () => Response.json({ settings: null }),
    "GET /api/users": () =>
      Response.json({
        users: [
          user("1", "Ada", "administrator"),
          user("2", "Bo"),
          user("3", "Cy", "viewer"),
          { ...user("4", "Gone"), active: false },
        ],
      }),
    "GET /api/connections": () =>
      Response.json({
        connections: [
          { id: "c1", name: "Shop", access: "sql", default_access: "none" },
          { id: "c2", name: "Stock", access: "sql", default_access: "view" },
        ],
      }),
    "GET /api/groups": () => Response.json({ providers: [], groups: [], session_hours: null, unread: [], kept: [] }),
    "GET /api/people-groups": () => Response.json({ groups: [sales] }),
    "GET /api/people-groups/s": () => Response.json({ ...sales, people: [person("2", "Bo")] }),
  });
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const choose = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};

it("lists the groups beside the people, and makes one", async () => {
  const { sent, routes: answers, router } = open("/users");
  fireEvent.click(await screen.findByRole("tab", { name: "Groups" }));
  const row = await screen.findByRole("row", { name: /Sales/ });
  expect(row.textContent).toContain("Made here, 1 person");
  expect(row.textContent).toContain("Explore on Shop");
  press("Create a group");
  answers["POST /api/people-groups"] = () =>
    Response.json(
      { error: { code: "name_taken", message: "There is a group with this name already." } },
      { status: 409 },
    );
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: " Sales " } });
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create group" }));
  expect(await screen.findByText("There is a group with this name already.")).toBeDefined();
  answers["POST /api/people-groups"] = () => Response.json({ ...sales, members: 0, access: [] }, { status: 201 });
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Create group" }));
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/users/groups/s");
  });
  expect(sent("POST /api/people-groups")).toEqual([{ name: "Sales" }, { name: "Sales" }]);
});

it("keeps the focus on the tab that the arrow keys choose", async () => {
  open("/users");
  const first = await screen.findByRole("tab", { name: "People" });
  first.focus();
  fireEvent.keyDown(first, { key: "ArrowRight" });
  await waitFor(() => {
    expect(screen.getByRole("tab", { name: "Groups" }).getAttribute("aria-selected")).toBe("true");
  });
  expect(document.activeElement).toBe(screen.getByRole("tab", { name: "Groups" }));
});

it("stays where the person is if a group is made after its dialog was closed", async () => {
  const { routes: answers, router } = open("/users/groups");
  let answer: () => void = () => undefined;
  answers["POST /api/people-groups"] = () =>
    new Promise((resolve) => {
      answer = () => {
        resolve(Response.json(sales, { status: 201 }));
      };
    });
  await screen.findByRole("row", { name: /Sales/ });
  press("Create a group");
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Late" } });
  press("Create group");
  press("Cancel");
  answer();
  expect((await screen.findAllByText(/The group “Late” was created/)).length).toBeGreaterThan(0);
  expect(router.state.location.pathname).toBe("/users/groups");
});

it("adds several people at once, and only those who are not in it", async () => {
  const { sent, routes: answers } = open("/users/groups/s");
  answers["POST /api/people-groups/s/members"] = done;
  fireEvent.click(await screen.findByRole("button", { name: "Add people" }));
  const dialog = within(screen.getByRole("dialog"));
  fireEvent.click(await dialog.findByLabelText("Cy"));
  expect(dialog.queryByLabelText("Bo")).toBeNull();
  expect(dialog.queryByLabelText("Gone")).toBeNull();
  // Who is hidden by the search stays chosen.
  fireEvent.change(dialog.getByRole("searchbox"), { target: { value: "ada" } });
  expect(dialog.queryByLabelText("Cy")).toBeNull();
  fireEvent.click(dialog.getByLabelText("Ada"));
  fireEvent.click(dialog.getByRole("button", { name: "Add 2 people" }));
  await waitFor(() => {
    expect(sent("POST /api/people-groups/s/members")).toEqual([{ user_ids: ["3", "1"] }]);
  });
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});

it("takes people out, and changes what the group gives", async () => {
  const { sent, routes: answers } = open("/users/groups/s");
  Object.assign(answers, {
    "DELETE /api/people-groups/s/members/2": done,
    "PUT /api/people-groups/s/connections/c1": done,
    "PUT /api/people-groups/s/connections/c2": done,
    "DELETE /api/people-groups/s/connections/c1": done,
  });
  fireEvent.click(await screen.findByRole("button", { name: "Take out Bo" }));
  await waitFor(() => {
    expect(sent("DELETE /api/people-groups/s/members/2")).toHaveLength(1);
  });
  const level = screen.getByLabelText<HTMLSelectElement>("Access to Shop");
  expect([...level.options].map(({ value }) => value)).toEqual(["view", "explore", "sql"]);
  choose("Access to Shop", "sql");
  press("Change the access to Shop");
  await waitFor(() => {
    expect(sent("PUT /api/people-groups/s/connections/c1")).toEqual([{ access: "sql" }]);
  });
  // Only connections that it does not give yet.
  const connection = await screen.findByLabelText<HTMLSelectElement>("Connection");
  expect([...connection.options].map(({ value }) => value)).toEqual(["", "c2"]);
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Give access" }).getAttribute("aria-busy")).not.toBe("true");
  });
  choose("Connection", "c2");
  press("Give access");
  await waitFor(() => {
    expect(sent("PUT /api/people-groups/s/connections/c2")).toEqual([{ access: "view" }]);
  });
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Remove the access to Shop" }).getAttribute("aria-busy")).not.toBe(
      "true",
    );
  });
  press("Remove the access to Shop");
  await waitFor(() => {
    expect(sent("DELETE /api/people-groups/s/connections/c1")).toHaveLength(1);
  });
});

it("says how many people lose something before a group is deleted", async () => {
  const { sent, routes: answers, router } = open("/users/groups/s");
  answers["DELETE /api/people-groups/s"] = done;
  // Neither of the others has anything from the group.
  answers["GET /api/people-groups/s"] = () =>
    Response.json({
      ...sales,
      members: 3,
      people: [person("1", "Ada", "administrator"), person("2", "Bo"), { ...person("4", "Gone"), active: false }],
    });
  fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
  expect(screen.getByText(/1 person immediately loses the access that only this group gives/)).toBeDefined();
  press("Delete group");
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/users/groups");
  });
  expect(sent("DELETE /api/people-groups/s")).toHaveLength(1);
});

it("shows the groups of a person, and changes only those that are made here", async () => {
  const { sent, routes: answers } = open("/users/3/access");
  Object.assign(answers, {
    "GET /api/users/3/groups": () =>
      Response.json({
        groups: [
          { id: "a", provider: null, group: "Analysts" },
          { id: "g", provider: "oidc", group: "Data Team" },
        ],
      }),
    "GET /api/users/3/connections": () =>
      Response.json({
        connections: [
          {
            id: "c1",
            name: "Shop",
            default_access: "none",
            grant: "none",
            groups: [{ id: "a", provider: null, group: "Analysts", access: "sql" }],
            access: "view",
          },
        ],
      }),
    "DELETE /api/people-groups/a/members/3": done,
    "POST /api/people-groups/s/members": done,
  });
  const groups = within(await screen.findByRole("table", { name: "Groups of Cy" }));
  expect(groups.getByRole("row", { name: /Data Team/ }).textContent).toContain("Example Inc. decides who is in it");
  expect(groups.getAllByRole("button")).toHaveLength(1);
  // The group wins over the exception, and the page says so.
  const row = await screen.findByRole("row", { name: /^Shop/ });
  expect(row.textContent).toContain("Group “Analysts”Override: None");
  choose("Add to a group", "s");
  press("Add");
  await waitFor(() => {
    expect(sent("POST /api/people-groups/s/members")).toEqual([{ user_ids: ["3"] }]);
  });
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Take out of Analysts" }).getAttribute("aria-busy")).not.toBe("true");
  });
  press("Take out of Analysts");
  await waitFor(() => {
    expect(sent("DELETE /api/people-groups/a/members/3")).toHaveLength(1);
  });
});

it("gives a group access on the page of the connection", async () => {
  const { sent, routes: answers } = open("/connections/c1/access");
  Object.assign(answers, {
    "GET /api/connections/c1": () =>
      Response.json({ id: "c1", name: "Shop", access: "sql", default_access: "none", has_password: true }),
    "GET /api/connections/c1/grants": () =>
      Response.json({
        grants: [],
        groups: [
          { id: "g", provider: "oidc", group: "Data Team", access: "view" },
          { id: "a", provider: null, group: "Analysts", access: "view" },
        ],
        members: [],
      }),
    "PUT /api/people-groups/s/connections/c1": done,
    "DELETE /api/people-groups/a/connections/c1": done,
  });
  const groups = within(await screen.findByRole("table", { name: "Groups with access" }));
  // Only what is made here can be changed in place.
  expect(groups.getAllByRole("button", { name: /^Remove/ })).toHaveLength(1);
  await screen.findByRole("option", { name: "Sales" });
  choose("Group", "s");
  choose("Access of the group", "sql");
  fireEvent.click(
    within(screen.getByRole("form", { name: "Give access to a group" })).getByRole("button", { name: "Give access" }),
  );
  await waitFor(() => {
    expect(sent("PUT /api/people-groups/s/connections/c1")).toEqual([{ access: "sql" }]);
  });
});

it("puts a new person into groups, and counts what those give", async () => {
  const { sent, routes: answers } = open("/users");
  answers["POST /api/users"] = () =>
    Response.json({ ...user("5", "Di"), password_link: { token: "t", expires_at: "2026-02-01T10:00:00Z" } });
  answers["POST /api/people-groups/s/members"] = done;
  fireEvent.click(await screen.findByRole("button", { name: "Add user" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(await dialog.findByText(/^They will not see the data of Shop\./)).toBeDefined();
  fireEvent.click(await dialog.findByLabelText("Sales"));
  // A viewer gets no more than View from it.
  expect(dialog.getByText("Gives View on Shop")).toBeDefined();
  expect(dialog.queryByText(/^They will not see/)).toBeNull();
  fireEvent.input(dialog.getByLabelText("Name"), { target: { value: "Di" } });
  fireEvent.input(dialog.getByLabelText("Email"), { target: { value: "di@example.com" } });
  fireEvent.click(dialog.getByRole("button", { name: "Add user" }));
  await screen.findByLabelText("Link");
  expect(sent("POST /api/people-groups/s/members")).toEqual([{ user_ids: ["5"] }]);
});
