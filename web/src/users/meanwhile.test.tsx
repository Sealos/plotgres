import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it } from "vitest";

import type { UserAccount } from "../api/types";
import { routes as pages } from "../routes";
import { type Handler, serve } from "../test/server";

afterEach(cleanup);

const ada = { id: "1", name: "Ada", email: "ada@example.com", role: "administrator" };
const bo: UserAccount = {
  id: "2",
  name: "Bo",
  email: "bo@example.com",
  role: "editor",
  active: true,
  has_password: true,
  last_sign_in_at: null,
  has_identity: false,
  connected_providers: [],
  connect_by_email: true,
  can_allow_email: false,
};
const link = { token: "secret-token", expires_at: "2026-02-01T10:00:00Z" };
const refuse = (status: number, code: string, message: string) => () =>
  Response.json({ error: { code, message } }, { status });
const forbidden = refuse(403, "forbidden", "Your role does not allow this.");

/** What the server knows can change while the page is open. */
function openAt(path: string, routes: Record<string, Handler> = {}) {
  const state = { account: ada, users: [{ ...bo, ...ada }, bo] as UserAccount[] };
  const server = serve({
    "GET /api/account": () => Response.json(state.account),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/users": () => Response.json({ users: state.users }),
    ...routes,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, state, router };
}

/** A request that is answered when the test says so. */
function later() {
  let answer: (response: Response) => void = () => undefined;
  const handler: Handler = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  return {
    handler,
    answer: async (body: unknown) => {
      await act(async () => {
        answer(body instanceof Response ? body : Response.json(body));
        await new Promise((resolve) => {
          setTimeout(resolve, 20);
        });
      });
    },
  };
}
const done = () => new Response(null, { status: 204 });

const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const confirm = (name: string) => {
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name }));
};
const openBo = async (routes: Record<string, Handler>) => {
  const page = openAt("/users/2", routes);
  await screen.findByRole("heading", { name: "Bo" });
  return page;
};

describe("a link to choose a password", () => {
  it("does not appear over what the person does after closing the dialog to add a user", async () => {
    const adding = later();
    openAt("/users", { "POST /api/users": adding.handler });
    await screen.findByRole("table", { name: "Users" });
    press("Add user");
    type("Name", "Cy");
    type("Email", "cy@example.com");
    const submit = () =>
      within(screen.getByRole("dialog", { name: "Add a user" })).getByRole("button", { name: "Add user" });
    fireEvent.click(submit());
    press("Cancel");
    press("Add user");
    type("Name", "Di");
    await adding.answer({ ...bo, id: "3", name: "Cy", password_link: link });
    expect(screen.queryByLabelText("Link")).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("Di");
    expect(screen.getAllByText(/^Cy was added, but the link was not shown/)).not.toHaveLength(0);
  });

  it("does not appear in the dialog about something else", async () => {
    const resetting = later();
    const { state } = await openBo({ "POST /api/users/2/password-link": resetting.handler });
    press("Reset password");
    confirm("Reset password");
    confirm("Cancel");
    press("Deactivate");
    const button = within(screen.getByRole("alertdialog")).getByRole("button", { name: "Deactivate" });
    expect(button.ariaBusy).not.toBe("true");
    state.users = [{ ...bo, has_password: false }];
    await resetting.answer(link);
    expect(screen.getByRole("alertdialog", { name: "Deactivate Bo?" })).toBeDefined();
    expect(screen.queryByLabelText("Link")).toBeNull();
    expect(screen.getAllByText(/^The password of Bo was reset, but the new link was not shown/)).not.toHaveLength(0);
    expect(screen.getByText(/has not chosen a password yet/)).toBeDefined();
  });

  it("is reported as not shown to someone who went to another user", async () => {
    const resetting = later();
    const { router, state } = await openBo({ "POST /api/users/2/password-link": resetting.handler });
    state.users.push({ ...bo, id: "3", name: "Cy" });
    press("Reset password");
    confirm("Reset password");
    await act(() => router.navigate("/users/3"));
    await screen.findByRole("heading", { name: "Cy" });
    await resetting.answer(link);
    expect(screen.queryByLabelText("Link")).toBeNull();
    expect(screen.getAllByText(/^The password of Bo was reset/)).not.toHaveLength(0);
  });
});

it("tells that a user was not added after the dialog was closed", async () => {
  const adding = later();
  openAt("/users", { "POST /api/users": adding.handler });
  await screen.findByRole("table", { name: "Users" });
  press("Add user");
  type("Name", "Cy");
  type("Email", "bo@example.com");
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Add user" }));
  expect(screen.getByLabelText("Name").closest("[inert]")).not.toBeNull();
  press("Cancel");
  await adding.answer(refuse(409, "email_taken", "Another user has this email.")());
  expect(screen.getAllByText("Cy was not added. Another user has this email.")).not.toHaveLength(0);
});

it("does not lose the focus if a deactivation works after its dialog was closed", async () => {
  const saving = later();
  const { state } = await openBo({ "PATCH /api/users/2": saving.handler });
  press("Deactivate");
  confirm("Deactivate");
  confirm("Cancel");
  state.users = [{ ...bo, active: false }];
  await saving.answer(state.users[0]);
  await screen.findByRole("button", { name: "Activate" });
  expect(document.activeElement).toBe(screen.getByRole("region", { name: "Sign-in" }));
});

it("does not show why one action failed in the dialog of another", async () => {
  const ending = later();
  await openBo({ "DELETE /api/users/2/sessions": ending.handler });
  press("End all sessions");
  confirm("End all sessions");
  confirm("Cancel");
  press("Deactivate");
  await ending.answer(refuse(500, "internal", "It broke.")());
  expect(
    screen.getByRole("alertdialog", { name: "Deactivate Bo?" }).querySelector(":scope > div [role=alert]")
      ?.textContent ?? "",
  ).not.toContain("It broke");
  expect(screen.getAllByText(/^Bo was not signed out. It broke/)).not.toHaveLength(0);
});

it("shows what the server knows if two changes are answered in the wrong order", async () => {
  const saving = later();
  const { state } = await openBo({ "PATCH /api/users/2": saving.handler });
  type("Name", "Bob");
  press("Save");
  state.users = [{ ...bo, name: "Bob", active: false }];
  await saving.answer({ ...bo, name: "Bob" });
  expect(await screen.findByText("This user cannot sign in.", { exact: false })).toBeDefined();
});

it("leaves the focus with someone who types while a user is activated", async () => {
  const activating = later();
  const { state } = openAt("/users/2", { "PATCH /api/users/2": activating.handler });
  state.users = [{ ...bo, active: false }];
  fireEvent.click(await screen.findByRole("button", { name: "Activate" }));
  screen.getByLabelText("Name").focus();
  state.users = [bo];
  await activating.answer(bo);
  await screen.findByRole("button", { name: "Deactivate" });
  expect(document.activeElement).toBe(screen.getByLabelText("Name"));
});

describe("someone who is not an administrator any more", () => {
  const gone = async () => {
    expect(await screen.findByRole("link", { name: "Go to the start page" })).toBeDefined();
    expect(screen.queryByText("bo@example.com")).toBeNull();
    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
  };

  it("sees nothing of a user after a refused save", async () => {
    const { state } = await openBo({ "PATCH /api/users/2": forbidden });
    state.users = [];
    type("Name", "Bob");
    press("Save");
    await gone();
  });

  it("sees nothing of a user after a refused action", async () => {
    await openBo({ "DELETE /api/users/2/sessions": forbidden });
    press("End all sessions");
    confirm("End all sessions");
    await gone();
  });

  it("sees nothing of a user after a refused activation", async () => {
    const { state } = openAt("/users/2", { "PATCH /api/users/2": forbidden });
    state.users = [{ ...bo, active: false }];
    fireEvent.click(await screen.findByRole("button", { name: "Activate" }));
    await gone();
  });

  it("sees nothing of a user who does not exist any more", async () => {
    await openBo({ "DELETE /api/users/2/sessions": refuse(404, "not_found", "There is no such user.") });
    press("End all sessions");
    confirm("End all sessions");
    await gone();
  });

  it("sees nothing of a user after a refused change of the access", async () => {
    const shop = { id: "c1", name: "Shop", default_access: "view", grant: null, access: "view" };
    const { routes } = openAt("/users/2/access", {
      "GET /api/users/2/connections": () => Response.json({ connections: [shop] }),
      "PUT /api/connections/c1/grants/2": forbidden,
    });
    fireEvent.change(await screen.findByLabelText("Access to Shop"), { target: { value: "sql" } });
    routes["GET /api/users/2/connections"] = forbidden;
    press("Change the access to Shop");
    await gone();
  });

  it("sees no users after a refused new one", async () => {
    openAt("/users", { "POST /api/users": forbidden });
    await screen.findByRole("table", { name: "Users" });
    press("Add user");
    type("Name", "Cy");
    type("Email", "cy@example.com");
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Add user" }));
    await gone();
  });

  it("does not get the role back from an older answer", async () => {
    const saving = later();
    const { state } = openAt("/users/1", { "PATCH /api/users/1": saving.handler });
    await screen.findByRole("heading", { name: "Ada" });
    type("Name", "Ada B");
    press("Save");
    state.account = { ...ada, role: "viewer" };
    await waitFor(() => {
      fireEvent.focus(window);
      expect(screen.getByRole("heading", { name: "Page not found" })).toBeDefined();
    });
    await saving.answer({ ...bo, ...ada, name: "Ada B" });
    expect(screen.getByRole("heading", { name: "Page not found" })).toBeDefined();
    expect(screen.queryByRole("link", { name: "Users" })).toBeNull();
  });
});

describe("one's own account", () => {
  const sessions = [
    { id: "s1", created_at: "2026-01-01T10:00:00Z", last_seen_at: "2026-01-01T10:00:00Z", current: true },
    { id: "s2", created_at: "2026-01-02T10:00:00Z", last_seen_at: "2026-01-02T10:00:00Z", current: false },
  ];
  const listed = { "GET /api/account/sessions": () => Response.json({ sessions }) };

  it("shows the name as it was stored, unless it was edited meanwhile", async () => {
    const saving = later();
    openAt("/account", { ...listed, "PATCH /api/account": saving.handler });
    const field = await screen.findByLabelText<HTMLInputElement>("Your name");
    type("Your name", " Ada B ");
    press("Save name");
    await saving.answer({ ...ada, name: "Ada B" });
    expect(field.value).toBe("Ada B");
    press("Save name");
    type("Your name", "Ada C");
    await saving.answer({ ...ada, name: "Ada B" });
    expect(field.value).toBe("Ada C");
  });

  it("keeps a new name if a check from before it is answered later", async () => {
    const saving = later();
    const checking = later();
    const { routes } = openAt("/account", { ...listed, "PATCH /api/account": saving.handler });
    await screen.findByLabelText("Your name");
    type("Your name", "Ada B");
    press("Save name");
    routes["GET /api/account"] = checking.handler;
    fireEvent.focus(window);
    await saving.answer({ ...ada, name: "Ada B" });
    await checking.answer(ada);
    expect(screen.getByRole("button", { name: /Ada B$/ })).toBeDefined();
  });

  it("leaves the focus in the password while a session ends", async () => {
    const ending = later();
    openAt("/account", { ...listed, "DELETE /api/account/sessions": ending.handler });
    fireEvent.click(await screen.findByRole("button", { name: "End all other sessions" }));
    const field = screen.getByLabelText("Current password");
    field.focus();
    await ending.answer(done());
    expect(document.activeElement).toBe(field);
  });
});

describe("the page to choose a password", () => {
  const check = { "POST /api/password-link/check": () => Response.json({ name: "Bo", email: "bo@example.com" }) };

  it("cannot be edited while the password is saved", async () => {
    const saving = later();
    openAt("/choose-password#one", { ...check, "POST /api/password-link": saving.handler });
    const field = await screen.findByLabelText("New password");
    type("New password", "four unrelated words");
    press("Save password");
    expect(field.closest("[inert]")).not.toBeNull();
    await saving.answer(refuse(503, "busy", "Try again.")());
    expect(field.closest("[inert]")).toBeNull();
  });

  it("names no user in its requests, because anyone can be signed in", async () => {
    const named: (string | null)[] = [];
    const note =
      (answer: () => Response): Handler =>
      (_, headers) => {
        named.push(headers.get("Plotgres-User-Id"));
        return answer();
      };
    openAt("/choose-password#one", {
      "POST /api/password-link/check": note(check["POST /api/password-link/check"]),
      "POST /api/password-link": note(done),
      "DELETE /api/session": note(done),
    });
    await screen.findByLabelText("New password");
    type("New password", "four unrelated words");
    press("Save password");
    fireEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    await waitFor(() => {
      expect(named).toEqual([null, null, null]);
    });
  });

  it("does not call back someone who opened another link while signing out", async () => {
    const leaving = later();
    const { router } = openAt("/choose-password#one", {
      ...check,
      "POST /api/password-link": done,
      "DELETE /api/session": leaving.handler,
    });
    await screen.findByLabelText("New password");
    type("New password", "four unrelated words");
    press("Save password");
    await screen.findByRole("heading", { name: "Your password is saved" });
    press("Sign in");
    await act(() => router.navigate("/choose-password#two"));
    await leaving.answer(done());
    expect(router.state.location.hash).toBe("#two");
  });
});
