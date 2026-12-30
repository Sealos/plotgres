import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { UserAccount } from "../api/types";
import { routes } from "../routes";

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

/** Answers like the server, and records what is changed. */
function openAt(path: string, answers: Record<string, unknown> = {}) {
  const changes: [string, unknown][] = [];
  const all: Record<string, unknown> = {
    "GET /api/account": ada,
    "GET /api/connections": { connections: [] },
    "GET /api/users": { users: [{ ...ada, active: true, has_password: true, last_sign_in_at: null }, bo] },
    ...answers,
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, { method = "GET", body }: RequestInit = {}) => {
      const request = `${method} ${address}`;
      if (method !== "GET") {
        changes.push([request, body === undefined ? undefined : JSON.parse(body as string)]);
      }
      const known = all[request];
      const answer: unknown = typeof known === "function" ? (known as () => unknown)() : known;
      return Promise.resolve(
        answer instanceof Response
          ? answer.clone()
          : answer === undefined
            ? new Response(null, { status: 204 })
            : Response.json(answer),
      );
    }),
  );
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
  return changes;
}
const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};

it("adds a user and shows the link once, with the token where no server sees it", async () => {
  const changes = openAt("/users", { "POST /api/users": { ...bo, id: "3", name: "Cy", password_link: link } });
  await screen.findByRole("table", { name: "Users" });
  press("Add user");
  const dialog = within(screen.getByRole("dialog", { name: "Add a user" }));
  type("Name", " Cy ");
  type("Email", "cy@example.com");
  fireEvent.click(dialog.getByRole("button", { name: "Add user" }));
  const field = await screen.findByLabelText<HTMLInputElement>("Link");
  expect(field.value).toBe(`${window.location.origin}/choose-password#secret-token`);
  expect(changes).toEqual([["POST /api/users", { name: "Cy", email: "cy@example.com", role: "viewer" }]]);
  press("Done");
  expect(screen.queryByLabelText("Link")).toBeNull();
});

it("says which data a new user will not see, and gives them access at once", async () => {
  const answers: Record<string, unknown> = {
    "GET /api/connections": {
      connections: [
        { id: "c1", name: "Shop", default_access: "none" },
        { id: "c2", name: "Open", default_access: "view" },
        { id: "c3", name: "Costs", default_access: "none" },
      ],
    },
    "POST /api/users": { ...bo, id: "3", name: "Cy" },
    "PUT /api/connections/c1/grants/3": null,
  };
  const changes = openAt("/users", answers);
  await screen.findByRole("table", { name: "Users" });
  press("Add user");
  const dialog = within(screen.getByRole("dialog", { name: "Add a user" }));
  type("Name", "Cy");
  type("Email", "cy@example.com");
  expect(await dialog.findByText(/^They will not see the data of Shop, Costs\./)).toBeDefined();
  fireEvent.change(dialog.getByLabelText("Shop"), { target: { value: "view" } });
  expect(dialog.getByText(/^They will not see the data of Costs\./)).toBeDefined();
  fireEvent.change(dialog.getByLabelText("Role"), { target: { value: "administrator" } });
  expect(dialog.queryByLabelText("Shop")).toBeNull();
  fireEvent.change(dialog.getByLabelText("Role"), { target: { value: "viewer" } });
  fireEvent.click(dialog.getByRole("button", { name: "Add user" }));
  await waitFor(() => {
    expect(screen.queryByRole("dialog", { name: "Add a user" })).toBeNull();
  });
  // Only what is another one than the default.
  expect(changes).toEqual([
    ["POST /api/users", { name: "Cy", email: "cy@example.com", role: "viewer" }],
    ["PUT /api/connections/c1/grants/3", { access: "view" }],
  ]);
});

it("finds users by name, email and role", async () => {
  openAt("/users");
  await screen.findByRole("table", { name: "Users" });
  type("Search users", "editor bo@");
  expect(screen.getAllByRole("row")).toHaveLength(2);
  type("Search users", "nobody");
  expect(screen.getByText("Nobody found")).toBeDefined();
});

it("sends only what was changed, so that an old page takes nothing back", async () => {
  const changes = openAt("/users/2", { "PATCH /api/users/2": { ...bo, name: "Bob" } });
  await screen.findByRole("heading", { name: "Bo" });
  type("Name", "Bob");
  press("Save");
  expect(await screen.findByRole("heading", { name: "Bob" })).toBeDefined();
  expect(changes).toEqual([["PATCH /api/users/2", { name: "Bob" }]]);
});

it("does not give back a role that someone else removed meanwhile", async () => {
  const changes = openAt("/users/2", { "PATCH /api/users/2": { ...bo, name: "Bob", role: "viewer" } });
  await screen.findByRole("heading", { name: "Bo" });
  type("Name", "Bob");
  press("Save");
  await screen.findByRole("heading", { name: "Bob" });
  expect(screen.getByLabelText<HTMLSelectElement>("Role").value).toBe("viewer");
  type("Name", "Bobby");
  press("Save");
  await waitFor(() => {
    expect(changes).toHaveLength(2);
  });
  expect(changes[1]).toEqual(["PATCH /api/users/2", { name: "Bobby" }]);
});

it("keeps what the fields show apart from what is loaded again", async () => {
  const answers: Record<string, unknown> = { "POST /api/users/2/password-link": link, "PATCH /api/users/2": bo };
  const changes = openAt("/users/2", answers);
  await screen.findByRole("heading", { name: "Bo" });
  const before = fetch;
  // Someone else removes the role, and the reset loads the user again.
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, options?: RequestInit) =>
      address === "/api/users"
        ? Promise.resolve(Response.json({ users: [{ ...bo, role: "viewer", has_password: false }] }))
        : before(address, options),
    ),
  );
  press("Reset password");
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Reset password" }));
  await screen.findByText(/has not chosen a password yet/);
  type("Email", "bob@example.com");
  press("Save");
  await waitFor(() => {
    expect(changes).toHaveLength(2);
  });
  expect(changes[1]).toEqual(["PATCH /api/users/2", { email: "bob@example.com" }]);
});

/** Holds the answer to one request back until it is released. */
function holdBack(request: string) {
  const before = fetch;
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => {
    release = resolve;
  });
  vi.stubGlobal(
    "fetch",
    vi.fn(async (address: string, options: RequestInit = {}) => {
      const answer = await before(address, options);
      if (`${options.method ?? "GET"} ${address}` === request) {
        await released;
      }
      return answer;
    }),
  );
  return () => {
    release();
  };
}

it("keeps the focus and what is typed while a user is saved", async () => {
  const changes = openAt("/users/2", { "PATCH /api/users/2": { ...bo, name: "Bob" } });
  await screen.findByRole("heading", { name: "Bo" });
  const release = holdBack("PATCH /api/users/2");
  type("Name", " Bob ");
  press("Save");
  const email = screen.getByLabelText<HTMLInputElement>("Email");
  email.focus();
  type("Email", "bob@example.com");
  release();
  await screen.findByRole("heading", { name: "Bob" });
  expect(document.activeElement).toBe(email);
  expect(email.isConnected).toBe(true);
  expect(email.value).toBe("bob@example.com");
  expect(screen.getByLabelText<HTMLInputElement>("Name").value).toBe("Bob");
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Save" }).ariaBusy).not.toBe("true");
  });
  press("Save");
  await waitFor(() => {
    expect(changes).toHaveLength(2);
  });
  expect(changes[1]).toEqual(["PATCH /api/users/2", { email: "bob@example.com" }]);
});

it("keeps the focus and what is typed while one's own password is changed", async () => {
  openAt("/account", { "GET /api/account/sessions": { sessions: [] } });
  await screen.findByRole("heading", { name: "Your account" });
  const release = holdBack("PUT /api/account/password");
  type("Current password", "the old password");
  type("New password", "four unrelated words");
  press("Change password");
  const next = screen.getByLabelText<HTMLInputElement>("New password");
  next.focus();
  type("New password", "typed meanwhile");
  release();
  await screen.findByText(/^Password changed/);
  expect(document.activeElement).toBe(next);
  expect(next.value).toBe("typed meanwhile");
  expect(screen.getByLabelText<HTMLInputElement>("Current password").value).toBe("");
});

it("says that a changed email ends an earlier link", async () => {
  const invited = { ...bo, has_password: false };
  openAt("/users/2", {
    "GET /api/users": { users: [invited] },
    "PATCH /api/users/2": { ...invited, email: "right@example.com" },
  });
  await screen.findByRole("heading", { name: "Bo" });
  type("Email", "right@example.com");
  press("Save");
  expect(await screen.findByText(/An earlier link stopped working/)).toBeDefined();
});

it("explains that the password was chosen meanwhile instead of removing it", async () => {
  const answers: Record<string, unknown> = {
    "GET /api/users": { users: [{ ...bo, has_password: false }] },
    "POST /api/users/2/password-link": Response.json(
      { error: { code: "password_changed", message: "Chosen meanwhile." } },
      { status: 409 },
    ),
  };
  const changes = openAt("/users/2", answers);
  fireEvent.click(await screen.findByRole("button", { name: "Create a new link" }));
  const before = fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, options?: RequestInit) =>
      address === "/api/users" ? Promise.resolve(Response.json({ users: [bo] })) : before(address, options),
    ),
  );
  fireEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Create link" }));
  expect(await screen.findByText("Chosen meanwhile.")).toBeDefined();
  expect(changes).toEqual([["POST /api/users/2/password-link", { has_password: false }]]);
  // The question is now the one that fits.
  expect(await screen.findByRole("alertdialog", { name: "Reset the password of Bo?" })).toBeDefined();
});

it("offers no reset or deactivation of oneself", async () => {
  openAt("/users/1");
  await screen.findByRole("heading", { name: "Ada" });
  expect(screen.getByRole("link", { name: "your account" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Deactivate" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Reset password" })).toBeNull();
});

it("goes back to the default access, and makes exceptions", async () => {
  const changes = openAt("/users/2/access", {
    "GET /api/users/2/connections": {
      connections: [
        { id: "c1", name: "Shop", default_access: "view", grant: "sql", access: "sql" },
        { id: "c2", name: "Bank", default_access: "none", grant: null, access: "none" },
      ],
    },
  });
  const choose = async (connection: string, level: string) => {
    fireEvent.change(await screen.findByLabelText(`Access to ${connection}`), { target: { value: level } });
    press(`Change the access to ${connection}`);
  };
  await choose("Shop", "default");
  await waitFor(() => {
    expect(changes).toHaveLength(1);
  });
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Change the access to Shop" }).ariaBusy).not.toBe("true");
  });
  await choose("Bank", "explore");
  await waitFor(() => {
    expect(changes).toHaveLength(2);
  });
  expect(changes).toEqual([
    ["DELETE /api/connections/c1/grants/2", undefined],
    ["PUT /api/connections/c2/grants/2", { access: "explore" }],
  ]);
});

it("hides the pages from everyone else", async () => {
  openAt("/users", { "GET /api/account": { ...ada, role: "editor" } });
  expect(await screen.findByRole("heading", { name: "Page not found" })).toBeDefined();
});

it("chooses a password with a link", async () => {
  const changes = openAt("/choose-password#secret-token", {
    "POST /api/password-link/check": { name: "Bo", email: "bo@example.com" },
  });
  await screen.findByRole("heading", { name: "Choose a password" });
  expect(screen.getByText("bo@example.com")).toBeDefined();
  expect(screen.queryByRole("checkbox")).toBeNull();
  type("New password", "short");
  press("Save password");
  expect(screen.getByText("Use at least 12 characters.")).toBeDefined();
  type("New password", "four unrelated words");
  press("Save password");
  expect(await screen.findByRole("heading", { name: "Your password is saved" })).toBeDefined();
  expect(changes.at(-1)).toEqual([
    "POST /api/password-link",
    { token: "secret-token", password: "four unrelated words" },
  ]);
});

describe("whoever chose a password", () => {
  const refuse = (status: number, code: string) => () =>
    Response.json({ error: { code, message: `It says ${code}.` } }, { status });
  async function choose(answers: Record<string, unknown>) {
    const changes = openAt("/choose-password#secret-token", {
      "GET /api/account": refuse(401, "sign_in_required"),
      "POST /api/password-link/check": { name: "Bo", email: "bo@example.com" },
      ...answers,
    });
    await screen.findByLabelText("New password");
    type("New password", "four unrelated words");
    press("Save password");
    return changes;
  }
  const signIn = ["POST /api/session", { email: "bo@example.com", password: "four unrelated words" }];

  it("is signed in", async () => {
    let isIn = false;
    const changes = await choose({
      "GET /api/account": () => (isIn ? Response.json(bo) : refuse(401, "sign_in_required")()),
      "POST /api/session": () => {
        isIn = true;
        return Response.json(bo);
      },
    });
    expect(await screen.findByRole("navigation", { name: "Main" })).toBeDefined();
    expect(changes.slice(1)).toEqual([
      ["POST /api/password-link", { token: "secret-token", password: "four unrelated words" }],
      signIn,
    ]);
  });

  it("still needs the second factor", async () => {
    const changes = await choose({ "POST /api/session": refuse(401, "second_factor_required") });
    expect(await screen.findByRole("heading", { name: "Enter your code" })).toBeDefined();
    expect(screen.getByLabelText(/code/i)).toBeDefined();
    expect(changes.at(-1)).toEqual(signIn);
  });

  it("learns why it does not work, for example if the account was deactivated meanwhile", async () => {
    await choose({ "POST /api/session": refuse(401, "invalid_credentials") });
    expect(await screen.findByRole("heading", { name: "Your password is saved" })).toBeDefined();
    expect(screen.getByText("It says invalid_credentials.")).toBeDefined();
  });

  it("does not take the place of somebody else at this browser", async () => {
    const changes = await choose({ "GET /api/account": ada });
    expect(await screen.findByRole("heading", { name: "Your password is saved" })).toBeDefined();
    expect(changes.at(-1)?.[0]).toBe("POST /api/password-link");
  });
});

it("disconnects the providers with a link for a forgotten password, unless told otherwise", async () => {
  for (const disconnect of [true, false]) {
    const changes = openAt("/choose-password#secret-token", {
      "POST /api/password-link/check": { name: "Bo", email: "bo@example.com", disconnects_providers: true },
    });
    const box = await screen.findByLabelText<HTMLInputElement>("Also disconnect my sign-in providers");
    expect(box.checked).toBe(true);
    if (!disconnect) {
      fireEvent.click(box);
    }
    type("New password", "four unrelated words");
    press("Save password");
    await screen.findByRole("heading", { name: "Your password is saved" });
    expect(changes.at(-1)).toEqual([
      "POST /api/password-link",
      { token: "secret-token", password: "four unrelated words", disconnect_providers: disconnect },
    ]);
    cleanup();
  }
});

it.each([
  ["/choose-password", 0],
  ["/choose-password#used", 1],
])("explains that the link %s does not work", async (path, requests) => {
  const changes = openAt(path, {
    "POST /api/password-link/check": Response.json(
      { error: { code: "invalid_password_link", message: "No." } },
      { status: 403 },
    ),
  });
  expect(await screen.findByRole("heading", { name: "This link does not work" })).toBeDefined();
  // It can also be one that somebody asked for at the sign-in.
  expect(screen.getByText(/24 hours.*one hour/)).toBeDefined();
  expect(changes).toHaveLength(requests);
});

const emailOn = {
  "GET /api/email": {
    settings: {
      host: "smtp.example.com",
      port: 587,
      tls: "starttls",
      username: "",
      from: "p@example.com",
      allowed_domains: [],
    },
  },
};
const message = {
  id: "d1",
  channel: "email",
  kind: "invitation",
  user: { id: "2", name: "Bo" },
  recipient: "bo@example.com",
  status: "failed",
  attempts: 2,
  created_at: "2026-01-31T09:00:00Z",
  next_attempt_at: null,
  finished_at: "2026-01-31T09:01:00Z",
  error: "The server refused the recipient: 550 unknown.",
};

it("sends the link of a new user by email, unless the administrator wants to hand it over", async () => {
  const answers: Record<string, unknown> = {
    ...emailOn,
    "POST /api/users": { ...bo, id: "3", name: "Cy", email: "cy@example.com" },
  };
  const changes = openAt("/users", answers);
  await screen.findByRole("table", { name: "Users" });
  const add = async () => {
    press("Add user");
    const dialog = within(screen.getByRole("dialog", { name: "Add a user" }));
    type("Name", "Cy");
    type("Email", "cy@example.com");
    return { dialog, box: await dialog.findByLabelText<HTMLInputElement>("Send the link by email") };
  };
  const first = await add();
  expect(first.box.checked).toBe(true);
  fireEvent.click(first.dialog.getByRole("button", { name: "Add user" }));
  expect((await screen.findAllByText(/on its way to cy@example.com/)).length).toBeGreaterThan(0);
  expect(screen.queryByRole("dialog", { name: "Add a user" })).toBeNull();
  expect(screen.queryByLabelText("Link")).toBeNull();

  answers["POST /api/users"] = { ...bo, id: "3", name: "Cy", password_link: link };
  cleanup();
  const later = openAt("/users", answers);
  await screen.findByRole("table", { name: "Users" });
  const second = await add();
  fireEvent.click(second.box);
  fireEvent.click(second.dialog.getByRole("button", { name: "Add user" }));
  await screen.findByLabelText("Link");
  const body = { name: "Cy", email: "cy@example.com", role: "viewer" };
  expect(changes).toEqual([["POST /api/users", { ...body, send_email: true }]]);
  expect(later).toEqual([["POST /api/users", body]]);
});

it("resets a password by email", async () => {
  const changes = openAt("/users/2", emailOn);
  await screen.findByRole("heading", { name: "Bo" });
  press("Reset password");
  const dialog = within(screen.getByRole("alertdialog"));
  await dialog.findByLabelText("Send the link by email");
  expect(dialog.getByText(/They get a link by email/)).toBeDefined();
  fireEvent.click(dialog.getByRole("button", { name: "Reset password" }));
  // Only the server knows the address: someone else can have changed it meanwhile.
  await screen.findAllByText("A link to choose a password is on its way to Bo.");
  expect(changes).toEqual([["POST /api/users/2/password-link", { has_password: true, send_email: true }]]);
  expect(screen.queryByLabelText("Link")).toBeNull();
});

it("says why the link for a new user was not sent", async () => {
  openAt("/users/2", {
    ...emailOn,
    "GET /api/users": { users: [{ ...bo, has_password: false }] },
    "GET /api/deliveries?user_id=2": { deliveries: [message], next_before: null },
  });
  expect(await screen.findByText(/was not sent. The server refused the recipient: 550 unknown./)).toBeDefined();
});

it("looks again at the last message when a change can have cancelled it", async () => {
  const invited = { ...bo, has_password: false };
  openAt("/users/2", {
    ...emailOn,
    "GET /api/users": { users: [invited] },
    "GET /api/deliveries?user_id=2": { deliveries: [message], next_before: null },
    "PATCH /api/users/2": { ...invited, email: "bob@example.com" },
    "POST /api/users/2/password-link": link,
  });
  const looks = () => vi.mocked(fetch).mock.calls.filter(([path]) => path === "/api/deliveries?user_id=2").length;
  await screen.findByText(/was not sent/);
  expect(looks()).toBe(1);

  press("Create a new link");
  const dialog = within(screen.getByRole("alertdialog"));
  fireEvent.click(await dialog.findByLabelText("Send the link by email"));
  fireEvent.click(dialog.getByRole("button", { name: "Create link" }));
  await screen.findByLabelText("Link");
  await waitFor(() => {
    expect(looks()).toBe(2);
  });
  press("Done");

  type("Email", "bob@example.com");
  press("Save");
  await waitFor(() => {
    expect(looks()).toBe(3);
  });
});
