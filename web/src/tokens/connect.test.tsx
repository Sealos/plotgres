import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes } from "../routes";
import { goTo } from "../session/goTo";
import { type Handler, serve } from "../test/server";
import type { AskedAccess } from "./types";

vi.mock("../session/goTo", async (load) => ({ ...(await load<typeof import("../session/goTo")>()), goTo: vi.fn() }));

const query = "client_id=https%3A%2F%2Fclaude.ai%2Fclient&state=a%26b";
const asked: AskedAccess = {
  name: "Claude",
  host: "claude.ai",
  on_computer: false,
  scopes: ["library:read", "sql:run"],
  max_days: 90,
  needs_password: true,
  paused: false,
  has_groups: false,
  problem: null,
  decline_url: "https://claude.ai/callback?error=access_denied",
};

beforeEach(() => {
  sessionStorage.clear();
  vi.mocked(goTo).mockClear();
});

function open(more: Record<string, Handler>, address = `/connect?${query}`, role = "editor") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role }),
    "POST /api/oauth/check": () => Response.json(asked),
    ...more,
  });
  const router = createMemoryRouter(routes, { initialEntries: [address] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};

it("says who asks, offers only what is asked for, and goes back with the answer", async () => {
  const { sent, router } = open({
    "POST /api/oauth/agree": () => Response.json({ url: "https://claude.ai/callback?code=c" }),
  });
  expect(await screen.findByText("claude.ai")).toBeDefined();
  expect(screen.getByText(/for you, Ada \(ada@example.com\)/)).toBeDefined();
  // The address keeps nothing, and the server gets all of it as it was.
  expect(router.state.location.search).toBe("");
  expect(sent("POST /api/oauth/check").at(-1)).toEqual({ query });
  expect(screen.getByLabelText<HTMLInputElement>("Open and run questions and dashboards").checked).toBe(true);
  expect(screen.getByLabelText<HTMLInputElement>("Run SQL").checked).toBe(false);
  expect(screen.queryByLabelText("Read tables and columns")).toBeNull();
  press("Connect");
  expect(await screen.findByText("Enter your password.")).toBeDefined();
  expect(sent("POST /api/oauth/agree")).toEqual([]);
  fireEvent.change(screen.getByLabelText("Your password in Plotgres", { selector: "input" }), {
    target: { value: "a long password" },
  });
  press("Connect");
  await waitFor(() => {
    expect(goTo).toHaveBeenCalledWith("https://claude.ai/callback?code=c");
  });
  expect(sent("POST /api/oauth/agree")).toEqual([
    { query, scopes: ["library:read"], expires_in_days: 30, password: "a long password" },
  ]);
  expect(await screen.findByText("Going back to Claude")).toBeDefined();
  expect(sessionStorage.getItem("plotgres.connect")).toBeNull();
});

it("asks for a code too from somebody with a second factor", async () => {
  const { sent } = open({
    "POST /api/oauth/check": () => Response.json({ ...asked, needs_code: true }),
    "POST /api/oauth/agree": () =>
      Response.json({ error: { code: "wrong_code", message: "This code is wrong." } }, { status: 403 }),
  });
  await screen.findByText("claude.ai");
  fireEvent.change(screen.getByLabelText("Your password in Plotgres", { selector: "input" }), {
    target: { value: "a long password" },
  });
  press("Connect");
  expect(await screen.findByText("Enter a code.")).toBeDefined();
  expect(sent("POST /api/oauth/agree")).toEqual([]);
  fireEvent.change(screen.getByLabelText("Code from your authenticator app"), { target: { value: "123456" } });
  press("Connect");
  expect(await screen.findByText("This code is wrong.")).toBeDefined();
  expect(sent("POST /api/oauth/agree")).toEqual([
    { query, scopes: ["library:read"], expires_in_days: 30, password: "a long password", code: "123456" },
  ]);
  expect(goTo).not.toHaveBeenCalled();
});

it("shows the field for a code when the second factor was set up after the page was loaded", async () => {
  const refusals = ["second_factor_required", "code_used"];
  const { sent } = open({
    "POST /api/oauth/agree": () => {
      const code = refusals.shift();
      return code === undefined
        ? Response.json({ url: "https://claude.ai/callback?code=c" })
        : Response.json({ error: { code, message: `Refused: ${code}` } }, { status: 403 });
    },
  });
  await screen.findByText("claude.ai");
  expect(screen.queryByLabelText("Code from your authenticator app")).toBeNull();
  fireEvent.change(screen.getByLabelText("Your password in Plotgres", { selector: "input" }), {
    target: { value: "a long password" },
  });
  press("Connect");
  const field = await screen.findByLabelText("Code from your authenticator app");
  expect(screen.getAllByText("Refused: second_factor_required")).toHaveLength(1);
  await waitFor(() => {
    expect(document.activeElement).toBe(field);
  });
  // It stays when the error goes, and is asked for from now on.
  fireEvent.input(field, { target: { value: "1" } });
  expect(screen.queryByText("Refused: second_factor_required")).toBeNull();
  fireEvent.input(field, { target: { value: "" } });
  press("Connect");
  expect(await screen.findByText("Enter a code.")).toBeDefined();
  fireEvent.input(field, { target: { value: "123456" } });
  press("Connect");
  expect(await screen.findByText("Refused: code_used")).toBeDefined();
  fireEvent.input(field, { target: { value: "654321" } });
  press("Connect");
  await waitFor(() => {
    expect(goTo).toHaveBeenCalledWith("https://claude.ai/callback?code=c");
  });
  expect(sent("POST /api/oauth/agree").map((body) => (body as { code?: string }).code)).toEqual([
    undefined,
    "123456",
    "654321",
  ]);
});

it("goes back without anything when somebody does not want it", async () => {
  const { sent } = open({});
  await screen.findByText("claude.ai");
  press("Do not connect");
  expect(goTo).toHaveBeenCalledWith(asked.decline_url);
  expect(sent("POST /api/oauth/agree")).toEqual([]);
});

it("warns that any program on the computer can be the one that asks", async () => {
  open({ "POST /api/oauth/check": () => Response.json({ ...asked, on_computer: true }) });
  expect(await screen.findByText("Go on only if you just started this in Claude.")).toBeDefined();
});

it("leads nowhere when it is not known who asks", async () => {
  open({
    "POST /api/oauth/check": () =>
      Response.json(
        { error: { code: "application_not_allowed", message: "Applications of evil.example cannot connect here." } },
        { status: 403 },
      ),
  });
  expect(await screen.findByText("Applications of evil.example cannot connect here.")).toBeDefined();
  expect(screen.queryByRole("button", { name: "Connect" })).toBeNull();
  expect(goTo).not.toHaveBeenCalled();
});

it("says what is wrong with a request, and tells the application only after a click", async () => {
  open({
    "POST /api/oauth/check": () =>
      Response.json({
        ...asked,
        scopes: [],
        problem: "PKCE is required.",
        decline_url: "https://claude.ai/callback?error=invalid_request",
      }),
  });
  expect(await screen.findByText(/PKCE is required/)).toBeDefined();
  expect(goTo).not.toHaveBeenCalled();
  press("Back to the application");
  expect(goTo).toHaveBeenCalledWith("https://claude.ai/callback?error=invalid_request");
});

it("keeps the request while somebody signs in", async () => {
  let signedIn = false;
  const account = { id: "u1", name: "Ada", email: "ada@example.com", role: "editor" };
  open({
    "GET /api/account": () =>
      signedIn
        ? Response.json(account)
        : Response.json({ error: { code: "sign_in_required", message: "Sign in." } }, { status: 401 }),
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/sign-in": () => Response.json({ password: true, providers: [] }),
    "POST /api/session": () => {
      signedIn = true;
      return Response.json(account);
    },
  });
  fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "ada@example.com" } });
  fireEvent.change(screen.getByLabelText("Password", { selector: "input" }), { target: { value: "a long password" } });
  press("Sign in");
  expect(await screen.findByText("claude.ai")).toBeDefined();
});

it("lets somebody whose tokens are paused sign in again first, and then asks", async () => {
  const account = { id: "u1", name: "Ada", email: "ada@example.com", role: "editor" };
  let signedIn = true;
  let paused = true;
  const { sent, router } = open({
    "GET /api/account": () =>
      signedIn
        ? Response.json(account)
        : Response.json({ error: { code: "sign_in_required", message: "Sign in." } }, { status: 401 }),
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/sign-in": () => Response.json({ password: true, providers: [] }),
    "DELETE /api/session": () => {
      signedIn = false;
      return new Response(null, { status: 204 });
    },
    "POST /api/session": () => {
      signedIn = true;
      paused = false;
      return Response.json(account);
    },
    "POST /api/oauth/check": () => Response.json({ ...asked, paused, has_groups: true }),
  });
  expect(await screen.findByText("Sign in again first")).toBeDefined();
  expect(screen.getByText(/Do it through your provider/)).toBeDefined();
  expect(screen.queryByRole("button", { name: "Connect" })).toBeNull();
  press("Sign out");
  fireEvent.change(await screen.findByLabelText("Email"), { target: { value: "ada@example.com" } });
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/connect");
  });
  expect(router.state.location.search).toBe("");
  fireEvent.change(screen.getByLabelText("Password", { selector: "input" }), { target: { value: "a long password" } });
  press("Sign in");
  expect(await screen.findByRole("button", { name: "Connect" })).toBeDefined();
  expect(sent("POST /api/oauth/check").at(-1)).toEqual({ query });
  expect(sent("POST /api/oauth/agree")).toEqual([]);
});

it("lets somebody whose tokens are paused go back without signing out", async () => {
  const { sent } = open({ "POST /api/oauth/check": () => Response.json({ ...asked, paused: true }) });
  await screen.findByText("Sign in again first");
  expect(screen.queryByText(/through your provider/)).toBeNull();
  press("Do not connect");
  expect(goTo).toHaveBeenCalledWith(asked.decline_url);
  expect(sent("DELETE /api/session")).toEqual([]);
});

it("comes back to it from a provider, which knows only the page, and asks for nothing without a request", async () => {
  sessionStorage.setItem("plotgres.connect", query);
  const { sent } = open({}, "/connect");
  await screen.findByText("claude.ai");
  expect(sent("POST /api/oauth/check").at(-1)).toEqual({ query });
  sessionStorage.clear();
  open({}, "/connect");
  expect(await screen.findByText(/There is no request to answer here/)).toBeDefined();
});
