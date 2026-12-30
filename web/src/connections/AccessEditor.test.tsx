import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, it } from "vitest";

import type { ConnectionDetails } from "../api/types";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { AccessEditor } from "./AccessEditor";

afterEach(cleanup);

const person = (id: string, name: string) => ({ id, name, email: `${name}@example.com`, role: "editor", active: true });
const grantOf = (id: string, name: string, access: string) => ({
  user_id: id,
  name,
  email: `${name}@example.com`,
  role: "editor",
  access,
});

/** Everything is known at once, except the answer to a change. */
async function open(route: string) {
  let answer: () => void = () => undefined;
  const state = { grants: [grantOf("u1", "Bo", "view")] };
  const { routes } = serve({
    "GET /api/connections/c1/grants": () => Response.json(state),
    "GET /api/users": () => Response.json({ users: [person("u1", "Bo"), person("u2", "Cy"), person("u3", "Di")] }),
    [route]: () =>
      new Promise((resolve) => {
        answer = () => {
          resolve(new Response(null, { status: 204 }));
        };
      }),
  });
  const session = testSession({ user: { id: "a", name: "Ada", email: "ada@example.com", role: "administrator" } });
  render(
    <MemoryRouter>
      <ToastProvider>
        <SessionContext value={session}>
          <AccessEditor connection={{ id: "c1", default_access: "none" } as ConnectionDetails} />
        </SessionContext>
      </ToastProvider>
    </MemoryRouter>,
  );
  await screen.findByRole("option", { name: /^Cy/ });
  return {
    state,
    /** The next lists wait until the result is called. */
    holdList: () => {
      let release: () => void = () => undefined;
      const released = new Promise<void>((resolve) => {
        release = resolve;
      });
      routes["GET /api/connections/c1/grants"] = () => released.then(() => Response.json(state));
      return () => {
        release();
      };
    },
    arrive: () =>
      act(async () => {
        answer();
        await new Promise((resolve) => {
          setTimeout(resolve, 20);
        });
      }),
  };
}
const select = (label: string) => screen.getByLabelText<HTMLSelectElement>(label);
const choose = (label: string, value: string) => {
  fireEvent.change(select(label), { target: { value } });
};
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};

it("keeps a user who was chosen while another one was saved", async () => {
  const { state, arrive } = await open("PUT /api/connections/c1/grants/u2");
  choose("User", "u2");
  press("Give access");
  // Changing the level now could only be lost.
  expect(select("Access").closest("[inert]")).not.toBeNull();
  choose("User", "u3");
  select("User").focus();
  state.grants.push(grantOf("u2", "Cy", "view"));
  await arrive();
  await screen.findByRole("button", { name: "Remove the access of Cy" });
  expect(select("User").value).toBe("u3");
  expect(document.activeElement).toBe(select("User"));
});

it("chooses nobody after giving access", async () => {
  const { state, arrive } = await open("PUT /api/connections/c1/grants/u2");
  choose("User", "u2");
  press("Give access");
  state.grants.push(grantOf("u2", "Cy", "view"));
  await arrive();
  await waitFor(() => {
    expect(select("User").value).toBe("");
  });
});

it.each([
  ["explore", "explore"],
  // Back to what it was: also an edit.
  ["view", "view"],
  [undefined, "sql"],
])("keeps the level %s that was chosen while another one was saved", async (meanwhile, shown) => {
  const { state, arrive } = await open("PUT /api/connections/c1/grants/u1");
  choose("Access of Bo", "sql");
  press("Change the access of Bo");
  if (meanwhile !== undefined) {
    choose("Access of Bo", meanwhile);
  }
  state.grants = [grantOf("u1", "Bo", "sql")];
  await arrive();
  expect(select("Access of Bo").value).toBe(shown);
  expect(screen.queryAllByRole("button", { name: "Change the access of Bo" })).toHaveLength(shown === "sql" ? 0 : 1);
});

it("keeps a level that was chosen while the list was loaded again", async () => {
  const { state, arrive, holdList } = await open("PUT /api/connections/c1/grants/u1");
  const release = holdList();
  choose("Access of Bo", "sql");
  press("Change the access of Bo");
  await arrive();
  choose("Access of Bo", "view");
  state.grants = [grantOf("u1", "Bo", "sql")];
  await act(async () => {
    release();
    await new Promise((resolve) => {
      setTimeout(resolve, 20);
    });
  });
  expect(select("Access of Bo").value).toBe("view");
  expect(screen.getByRole("button", { name: "Change the access of Bo" })).toBeDefined();
});

it("says what people really get through a group", async () => {
  const { state, arrive } = await open("DELETE /api/connections/c1/grants/u1");
  const member = (id: string, name: string, role: string, active = true) => ({
    id: "g1",
    provider: "oidc",
    group: "Data",
    access: "sql",
    user_id: id,
    name,
    email: `${name}@example.com`,
    role,
    active,
  });
  Object.assign(state, {
    groups: [{ id: "g1", provider: "oidc", group: "Data", access: "sql" }],
    members: [member("u2", "Cy", "viewer"), member("u3", "Di", "editor", false), member("u4", "Ed", "administrator")],
  });
  press("Remove the access of Bo"); // Then the list is loaded again.
  await arrive();
  const row = async (name: RegExp) => (await screen.findByRole("row", { name })).textContent;
  expect(await row(/^Cy/)).toContain("Data: View");
  expect(await row(/^Cy/)).not.toContain("Deactivated");
  expect(await row(/^Di/)).toContain("Data: SQL");
  expect(await row(/^Di/)).toContain("Deactivated");
  expect(await row(/^Ed/)).toContain("Their role");
});
