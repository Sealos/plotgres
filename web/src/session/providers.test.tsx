import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes } from "../routes";
import { type Handler, serve, signInRequired } from "../test/server";
import { goTo } from "./goTo";

vi.mock("./goTo", async (original) => ({ ...(await original<typeof import("./goTo")>()), goTo: vi.fn() }));

const google = { id: "google", name: "Google" };
const ada = { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" };
const refused = (code: string, message: string) => () => Response.json({ error: { code, message, request_id: "R1" } }, { status: 403 });

function open(path: string, more: Record<string, Handler>) {
  const server = serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/account": signInRequired,
    "GET /api/sign-in": () => Response.json({ password: true, providers: [google] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/account/sessions": () => Response.json({ sessions: [] }),
    ...more,
  });
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { ...server, router };
}

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
  vi.mocked(goTo).mockClear();
});

it("offers the providers beside the password, and leads back to the page that was asked for", async () => {
  const { sent } = open("/questions?search=a%26b", { "POST /api/sign-in/google": () => Response.json({ url: "https://accounts.example/x" }) });
  const link = await screen.findByRole("link", { name: "Sign in with Google" });
  expect(screen.getByLabelText("Email")).toBeDefined();
  fireEvent.click(link);
  await waitFor(() => { expect(goTo).toHaveBeenCalledExactlyOnceWith("https://accounts.example/x"); });
  expect(sent("POST /api/sign-in/google")).toEqual([{ return_to: "/questions?search=a%26b" }]);
});

it("shows only the providers if passwords are turned off", async () => {
  open("/", { "GET /api/sign-in": () => Response.json({ password: false, providers: [google] }) });
  await screen.findByRole("link", { name: "Sign in with Google" });
  expect(screen.queryByLabelText("Email")).toBeNull();
  expect(screen.queryByText("or")).toBeNull();
});

it("shows the form for a password if the ways to sign in cannot be loaded", async () => {
  open("/", { "GET /api/sign-in": () => Response.json({}, { status: 500 }) });
  expect(await screen.findByLabelText("Email")).toBeDefined();
});

it("sends the answer of a provider once, and goes on", async () => {
  let signedIn = false;
  const { sent, router } = open("/sign-in/google/callback?code=C&state=S&iss=I&scope=x", {
    "GET /api/account": () => (signedIn ? Response.json(ada) : signInRequired()),
    "POST /api/sign-in/google/complete": () => {
      signedIn = true;
      return Response.json({ return_to: "/dashboards" });
    },
  });
  expect(await screen.findByText("Start with a database")).toBeDefined();
  expect(sent("POST /api/sign-in/google/complete")).toEqual([{ code: "C", state: "S", iss: "I", error: "" }]);
  expect(router.state.location.pathname).toBe("/dashboards");
});

it("says why someone cannot sign in, in the words of Plotgres", async () => {
  open("/sign-in/google/callback?error=access_denied&state=S&error_description=Call+this+number", {
    "POST /api/sign-in/google/complete": refused("no_account", "No account is connected to you."),
  });
  expect(await screen.findByText("No account is connected to you.")).toBeDefined();
  expect(document.body.textContent).not.toContain("Call this number");
  expect(screen.getByRole("link", { name: "Try again" }).getAttribute("href")).toBe("/sign-in/google");
});

it("leads back to the account when connecting a provider failed, and not to a sign-in as someone new", async () => {
  sessionStorage.setItem("plotgres.provider", "/account");
  open("/sign-in/google/callback?error=access_denied&state=S", { "POST /api/sign-in/google/complete": refused("sign_in_cancelled", "You cancelled.") });
  expect((await screen.findByRole("link", { name: "Try again" })).getAttribute("href")).toBe("/account");
});

it("opens a provider in another tab when a session ended, to keep what is on the page", async () => {
  let signedIn = true;
  open("/account", { "GET /api/account": () => (signedIn ? Response.json(ada) : signInRequired()) });
  await screen.findByRole("heading", { name: "Your account" });
  signedIn = false;
  fireEvent.focus(window);
  await screen.findByRole("dialog", { name: "Your session has ended" });
  expect((await screen.findByRole("link", { name: "Sign in with Google" })).getAttribute("target")).toBe("_blank");
});

const identity = { id: "i1", provider: "Google", issuer: "https://accounts.google.com", created_at: "2026-01-01T00:00:00Z", last_used_at: null };
const own = (hasPassword: boolean, identities: object[]) => ({
  "GET /api/account": () => Response.json(ada),
  "GET /api/account/identities": () => Response.json({ password: true, has_password: hasPassword, providers: [google], identities }),
});

it("connects a provider to an account after asking for the password", async () => {
  const { sent } = open("/account", {
    ...own(true, []),
    "POST /api/account/identities/google": () => Response.json({ url: "https://accounts.example/x" }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Connect Google" }));
  fireEvent.input(screen.getByLabelText("Your password in Plotgres"), { target: { value: "secret" } });
  fireEvent.click(screen.getByRole("button", { name: "Go to Google" }));
  await waitFor(() => { expect(goTo).toHaveBeenCalledWith("https://accounts.example/x"); });
  expect(sent("POST /api/account/identities/google")).toEqual([{ password: "secret" }]);
});

it("does not let someone without a password lock themselves out", async () => {
  open("/account", own(false, [identity]));
  await screen.findByRole("table", { name: "Connected accounts" });
  expect(screen.queryByRole("button", { name: /connect/i })).toBeNull();
  expect(screen.queryByLabelText("Current password")).toBeNull();
});

it("shows administrators the settings of the server, without secrets", async () => {
  open("/users/sign-in", {
    "GET /api/account": () => Response.json(ada),
    "GET /api/sign-in/settings": () => Response.json({
      password: false,
      providers: [{
        ...google,
        redirect_url: "https://plotgres.example/sign-in/google/callback",
        settings: [{ variable: "PLOTGRES_GOOGLE_CLIENT_ID", value: "abc" }, { variable: "PLOTGRES_GOOGLE_CLIENT_SECRET", value: null }],
      }],
    }),
  });
  expect((await screen.findByRole("row", { name: /PLOTGRES_GOOGLE_CLIENT_SECRET/ })).textContent).toBe("PLOTGRES_GOOGLE_CLIENT_SECRETSet");
  expect(screen.getByRole("row", { name: /PLOTGRES_GOOGLE_CLIENT_ID/ }).textContent).toContain("abc");
  expect(screen.getByText("https://plotgres.example/sign-in/google/callback")).toBeDefined();
  expect(screen.queryByRole("textbox")).toBeNull();
});
