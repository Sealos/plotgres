import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { expect, it } from "vitest";

import { describeChange, describeEvent } from "../activity/audit";
import { routes } from "../routes";
import { type Handler, serve } from "../test/server";
import { type ApiSettings, endsWithin, type OwnTokens, type Token } from "./types";

const token: Token = {
  id: "t1",
  name: "Nightly export",
  scopes: ["library:read"],
  user: { id: "u1", name: "Ada" },
  role: null,
  application: null,
  grants: [],
  created_by: { id: "u1", name: "Ada" },
  created_at: "2026-01-31T12:00:00Z",
  expires_at: "2026-03-01T12:00:00Z",
  last_used_at: null,
  expired: false,
  pauses_at: null,
  paused: false,
  stopped: false,
  has_groups: false,
};
const service: Token = {
  ...token,
  id: "t2",
  name: "Warehouse",
  user: null,
  role: "editor",
  grants: [{ connection: { id: "c1", name: "Shop" }, access: "view" }],
};
const own: OwnTokens = {
  enabled: true,
  mcp: true,
  application_hosts: [],
  max_days: 90,
  needs_password: true,
  tokens: [],
};
const settings: ApiSettings = {
  enabled: false,
  enabled_source: "app",
  max_days: 90,
  max_days_source: "app",
  mcp: false,
  mcp_source: "app",
  sign_in_days: 30,
  sign_in_days_source: "app",
  application_hosts: [],
  application_hosts_source: "app",
  can_sign_in: true,
  needs_password: true,
};

function open(address: string, role: string, more: Record<string, Handler>) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/account/sessions": () => Response.json({ sessions: [] }),
    "GET /api/account/identities": () =>
      Response.json({ password: true, has_password: true, providers: [], identities: [] }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [address] })} />);
  return server;
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const type = (label: string, value: string) => {
  fireEvent.change(screen.getByLabelText(label, { selector: "input, select" }), { target: { value } });
};

it("makes a token, shows it once and revokes it", async () => {
  let tokens: readonly Token[] = [];
  const { sent } = open("/account", "editor", {
    "GET /api/account/tokens": () => Response.json({ ...own, tokens }),
    "POST /api/account/tokens": () => {
      tokens = [token];
      return Response.json({ token, secret: "plotgres_pat_SECRET" }, { status: 201 });
    },
    "DELETE /api/account/tokens/t1": () => {
      tokens = [];
      return new Response(null, { status: 204 });
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "New token" }));
  type("Name", "Nightly export");
  fireEvent.click(screen.getByLabelText("Open and run questions and dashboards"));
  type("Your password in Plotgres", "a long password");
  press("Create token");
  expect(await screen.findByText("Choose what the token may be used for.")).toBeDefined();
  fireEvent.click(screen.getByLabelText("Open and run questions and dashboards"));
  fireEvent.click(screen.getByLabelText("Run SQL"));
  press("Create token");
  expect((await screen.findByLabelText<HTMLInputElement>("Token Nightly export")).value).toBe("plotgres_pat_SECRET");
  expect(sent("POST /api/account/tokens")).toEqual([
    { name: "Nightly export", scopes: ["library:read", "sql:run"], expires_in_days: 30, password: "a long password" },
  ]);
  // Right after it was made, the token is in what people copy.
  const connection = within(screen.getByRole("dialog"));
  expect(connection.getByLabelText<HTMLTextAreaElement>("Command for Claude Code").value).toBe(
    `claude mcp add --transport http plotgres ${window.location.origin}/api/mcp --header "Authorization: Bearer plotgres_pat_SECRET"`,
  );
  // It would stay in the history of the shell, so there is a command without it too.
  expect(connection.getByText(/stays in the history of your shell/)).toBeDefined();
  const asking = connection.getByLabelText<HTMLTextAreaElement>("Command that asks for the token").value;
  expect(asking).toBe(
    `read -rs TOKEN && claude mcp add --transport http plotgres ${window.location.origin}/api/mcp --header "Authorization: Bearer $TOKEN"`,
  );
  expect(
    JSON.parse(connection.getByLabelText<HTMLTextAreaElement>("Configuration for other applications").value),
  ).toEqual({
    mcpServers: {
      plotgres: {
        type: "http",
        url: `${window.location.origin}/api/mcp`,
        headers: { Authorization: "Bearer plotgres_pat_SECRET" },
      },
    },
  });
  press("Done");
  await waitFor(() => {
    expect(screen.queryByDisplayValue("plotgres_pat_SECRET")).toBeNull();
  });

  fireEvent.click(await screen.findByRole("button", { name: "Revoke the token Nightly export" }));
  press("Revoke token");
  expect(await screen.findByText("You have no tokens.")).toBeDefined();
});

it("keeps what was entered when the password is wrong, and offers a viewer only reading", async () => {
  open("/account", "viewer", {
    "GET /api/account/tokens": () => Response.json(own),
    "POST /api/account/tokens": () =>
      Response.json({ error: { code: "wrong_password", message: "The current password is wrong." } }, { status: 403 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "New token" }));
  expect(screen.queryByLabelText("Run SQL")).toBeNull();
  type("Name", "Script");
  type("Your password in Plotgres", "wrong");
  press("Create token");
  expect(await screen.findByText("The current password is wrong.")).toBeDefined();
  expect(screen.getByLabelText<HTMLInputElement>("Name", { selector: "input" }).value).toBe("Script");
});

it("shows the address of the MCP server at any time while it is on, with a placeholder for the token", async () => {
  let current: OwnTokens = { ...own, mcp: false };
  open("/account", "editor", { "GET /api/account/tokens": () => Response.json(current) });
  expect(await screen.findByRole("button", { name: "New token" })).toBeDefined();
  expect(screen.queryByLabelText("Address of the MCP server")).toBeNull();
  cleanup();
  current = own;
  open("/account", "editor", { "GET /api/account/tokens": () => Response.json(current) });
  expect((await screen.findByLabelText<HTMLInputElement>("Address of the MCP server")).value).toBe(
    `${window.location.origin}/api/mcp`,
  );
  expect(screen.getByLabelText<HTMLTextAreaElement>("Command for Claude Code").value).toContain("Bearer YOUR_TOKEN");
  expect(document.body.textContent).toContain("Those that only offer to sign in cannot");
  expect(document.body.textContent).toContain("inside a company network");
});

it("promises to build only to those who may", async () => {
  open("/account", "viewer", { "GET /api/account/tokens": () => Response.json(own) });
  expect(
    await screen.findByText(
      "An application such as Claude can find questions and run them for you, with one of your tokens.",
    ),
  ).toBeDefined();
  cleanup();
  open("/account", "editor", { "GET /api/account/tokens": () => Response.json(own) });
  expect(await screen.findByText(/run them and build dashboards for you/)).toBeDefined();
});

it("shows administrators the address in the settings, and offers a service token nothing that is for people", async () => {
  open("/settings", "administrator", {
    "GET /api/api-settings": () => Response.json({ ...settings, enabled: true, mcp: true }),
    "GET /api/tokens": () => Response.json({ tokens: [], next_before: null }),
  });
  expect((await screen.findByLabelText<HTMLInputElement>("Address of the MCP server")).value).toBe(
    `${window.location.origin}/api/mcp`,
  );
  press("New service token");
  type("Role", "editor");
  expect(screen.getByLabelText("Change questions and dashboards")).toBeDefined();
  expect(screen.queryByLabelText("Schedule questions and create alerts")).toBeNull();
});

it("says nothing about tokens while nobody may have one, except to who can change that", async () => {
  open("/account", "editor", { "GET /api/account/tokens": () => Response.json({ ...own, enabled: false }) });
  expect(await screen.findByText("Where you are signed in")).toBeDefined();
  expect(screen.queryByText("Access tokens")).toBeNull();
});

it("lets an administrator allow tokens and make one for nobody", async () => {
  let current = settings;
  let tokens: readonly Token[] = [token];
  const { sent } = open("/settings", "administrator", {
    "GET /api/api-settings": () => Response.json(current),
    "PUT /api/api-settings": (body) => {
      current = { ...current, ...(body as Partial<ApiSettings>) };
      return Response.json(current);
    },
    "GET /api/tokens": () => Response.json({ tokens, next_before: null }),
    "POST /api/tokens": () => {
      tokens = [service, token];
      return Response.json({ token: service, secret: "plotgres_svc_SECRET" }, { status: 201 });
    },
    "DELETE /api/tokens/t2": () => {
      tokens = [token];
      return new Response(null, { status: 204 });
    },
  });
  const list = await screen.findByRole("table", { name: "Access tokens" });
  expect(within(list).getByText("Of Ada")).toBeDefined();
  expect(within(list).getByText("Turned off")).toBeDefined();
  expect(screen.queryByRole("button", { name: "New service token" })).toBeNull();
  fireEvent.click(screen.getByLabelText("Allow access tokens"));
  type("Maximum lifetime of a token, in days", "20");
  type("Pause tokens after this many days without a sign-in", "0");
  expect(screen.queryByText("Tokens never pause,")).toBeNull();
  const form = screen.getByLabelText("Allow access tokens").closest("form");
  fireEvent.click(within(form ?? document.body).getByRole("button", { name: "Save" }));
  fireEvent.click(await screen.findByRole("button", { name: "New service token" }));
  expect(sent("PUT /api/api-settings")).toEqual([
    { enabled: true, max_days: 20, sign_in_days: 0, mcp: false, application_hosts: [] },
  ]);

  expect(screen.getByText("Tokens never pause,")).toBeDefined();
  type("Name", "Warehouse");
  type("Role", "editor");
  type("Access to Shop", "sql");
  type("Your password in Plotgres", "a long password");
  fireEvent.click(screen.getByLabelText("Run SQL"));
  press("Create token");
  expect(await screen.findByDisplayValue("plotgres_svc_SECRET")).toBeDefined();
  expect(sent("POST /api/tokens")).toEqual([
    {
      name: "Warehouse",
      role: "editor",
      scopes: ["library:read", "sql:run"],
      expires_in_days: 20,
      grants: [{ connection_id: "c1", access: "sql" }],
      password: "a long password",
    },
  ]);
  press("Done");
  expect(await screen.findByText("Service token, editor, created by Ada")).toBeDefined();

  // The dialog goes away together with the list that it belongs to, and its message stays.
  fireEvent.click(screen.getByRole("button", { name: "Revoke the token Warehouse" }));
  press("Revoke token");
  expect((await screen.findAllByText("The token Warehouse does not work any more.")).length).toBeGreaterThan(0);
  await waitFor(() => {
    expect(screen.queryByText("Service token, editor, created by Ada")).toBeNull();
  });
});

it("does not offer what the server decided", async () => {
  open("/settings", "administrator", {
    "GET /api/api-settings": () =>
      Response.json({
        ...settings,
        enabled_source: "environment",
        max_days_source: "environment",
        mcp_source: "environment",
        sign_in_days_source: "environment",
      }),
    "GET /api/tokens": () => Response.json({ tokens: [], next_before: null }),
  });
  expect((await screen.findByLabelText<HTMLInputElement>("Allow access tokens")).disabled).toBe(true);
  expect(screen.getByText("PLOTGRES_MCP")).toBeDefined();
  expect(screen.getByText("PLOTGRES_API_TOKEN_SIGN_IN_DAYS")).toBeDefined();
});

it("says when the tokens of someone without a password pause, and what makes them work again", async () => {
  const pauses_at = "2026-02-15T12:00:00Z";
  open("/account", "editor", {
    "GET /api/account/tokens": () =>
      Response.json({ ...own, needs_password: false, tokens: [{ ...token, pauses_at }] }),
  });
  expect(await screen.findByText(/^Your tokens pause on .*2026.*, unless you sign in again before\./)).toBeDefined();
  expect(screen.queryByText("Paused")).toBeNull();
});

it("says how someone with a group makes their tokens work again", async () => {
  const pauses_at = "2026-02-15T12:00:00Z";
  open("/account", "editor", {
    "GET /api/account/tokens": () =>
      Response.json({ ...own, needs_password: true, tokens: [{ ...token, pauses_at, has_groups: true }] }),
  });
  expect(
    await screen.findByText(
      /^Your tokens pause on .* Do it through your provider: a password ends what your groups give you/,
    ),
  ).toBeDefined();
});

it("says that tokens are paused", async () => {
  const paused = { ...token, pauses_at: "2026-02-15T12:00:00Z", paused: true };
  open("/account", "editor", {
    "GET /api/account/tokens": () => Response.json({ ...own, needs_password: false, tokens: [paused] }),
  });
  expect(await screen.findByText("Paused")).toBeDefined();
  expect(screen.getByText(/Sign out and sign in again, and they work again\./)).toBeDefined();
});

it("shows an administrator whose tokens pause", async () => {
  open("/settings", "administrator", {
    "GET /api/api-settings": () => Response.json({ ...settings, enabled: true }),
    "GET /api/tokens": () =>
      Response.json({
        tokens: [
          { ...token, pauses_at: "2026-02-15T12:00:00Z", paused: true },
          { ...token, id: "other", pauses_at: "2026-02-15T12:00:00Z", has_groups: true },
          service,
        ],
        next_before: null,
      }),
  });
  expect(await screen.findByText(/^Paused since .*, until Ada signs in again$/)).toBeDefined();
  expect(screen.getByText(/^Pauses .*, until Ada signs in again through their provider$/)).toBeDefined();
  expect(screen.getAllByText(/signs in again/)).toHaveLength(2);
});

it("offers no end later than what is allowed", () => {
  expect(endsWithin(90).map(({ value }) => value)).toEqual(["7", "30", "90"]);
  expect(endsWithin(1)).toEqual([{ value: "1", label: "After 1 day" }]);
  expect(endsWithin(400).at(-1)?.value).toBe("400");
});

it("describes what happened to tokens", () => {
  const event = { id: "e", occurred_at: "", actor: null, connection: null, ip_address: null, changes: [] };
  expect(
    describeEvent({ ...event, action: "token_created", target: { kind: "token", id: "t1", name: "Nightly" } }),
  ).toBe("Created the access token Nightly");
  expect(describeChange({ field: "scopes", old: null, new: "library:read, sql:run" })).toBe(
    "Used for: Open and run questions and dashboards, Run SQL",
  );
  expect(describeChange({ field: "mcp", old: "false", new: "true" })).toBe("MCP server: from no to yes");
});

it("says nothing about a pause after the end of a token", async () => {
  open("/account", "editor", {
    "GET /api/account/tokens": () =>
      Response.json({ ...own, needs_password: false, tokens: [{ ...token, pauses_at: "2026-04-01T12:00:00Z" }] }),
  });
  expect(await screen.findByText(/^Expires /)).toBeDefined();
  expect(screen.queryByText(/pause/i)).toBeNull();
});

it("asks for a code too from somebody with a second factor", async () => {
  const { sent } = open("/account", "editor", {
    "GET /api/account/tokens": () => Response.json({ ...own, needs_code: true }),
    "POST /api/account/tokens": () =>
      Response.json({ error: { code: "wrong_code", message: "This code is wrong." } }, { status: 403 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "New token" }));
  type("Name", "Nightly export");
  type("Your password in Plotgres", "a long password");
  press("Create token");
  expect(screen.getByText("Enter a code.")).toBeDefined();
  type("Code from your authenticator app", "123456");
  press("Create token");
  expect(await screen.findByText("This code is wrong.")).toBeDefined();
  expect(sent("POST /api/account/tokens")).toEqual([
    {
      name: "Nightly export",
      scopes: ["library:read"],
      expires_in_days: 30,
      password: "a long password",
      code: "123456",
    },
  ]);
});

it("lets an administrator name the applications, and then needs no token", async () => {
  let current: ApiSettings = { ...settings, enabled: true, mcp: true };
  const { sent } = open("/settings", "administrator", {
    "GET /api/api-settings": () => Response.json(current),
    "PUT /api/api-settings": (body) => {
      current = { ...current, ...(body as Partial<ApiSettings>) };
      return Response.json(current);
    },
    "GET /api/tokens": () =>
      Response.json({ tokens: [{ ...token, name: "Claude", application: "claude.ai" }], next_before: null }),
  });
  expect(await screen.findByText(/^Application of claude.ai, connected/)).toBeDefined();
  expect(screen.queryByLabelText("Command for Claude Code, without a token")).toBeNull();
  const field = screen.getByLabelText(/^Applications that people connect by signing in/);
  fireEvent.change(field, { target: { value: "claude.ai\nvscode.dev" } });
  fireEvent.click(within(field.closest("form") ?? document.body).getByRole("button", { name: "Save" }));
  expect((await screen.findByLabelText<HTMLTextAreaElement>("Command for Claude Code, without a token")).value).toBe(
    `claude mcp add --transport http plotgres ${window.location.origin}/api/mcp`,
  );
  expect(screen.getByText("Applications of claude.ai and vscode.dev need only this address.")).toBeDefined();
  expect(sent("PUT /api/api-settings")).toEqual([
    { enabled: true, max_days: 90, sign_in_days: 30, mcp: true, application_hosts: ["claude.ai", "vscode.dev"] },
  ]);
  expect(describeChange({ field: "application_hosts", old: "", new: "claude.ai" })).toBe(
    "Applications that people connect by signing in: from none to claude.ai",
  );
});

it("says what is missing when the server does not know its address", async () => {
  open("/settings", "administrator", {
    "GET /api/api-settings": () => Response.json({ ...settings, can_sign_in: false }),
    "GET /api/tokens": () => Response.json({ tokens: [], next_before: null }),
  });
  expect(await screen.findByText("PLOTGRES_PUBLIC_URL")).toBeDefined();
  expect(screen.getByLabelText<HTMLTextAreaElement>(/^Applications that people connect by signing in/).disabled).toBe(
    true,
  );
});
