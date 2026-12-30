import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, it, vi } from "vitest";

import type { Delivery } from "../api/types";
import { routes } from "../routes";
import { type Handler, serve, signInRequired } from "../test/server";
import { secondsToNextLook } from "./deliveries";

afterEach(cleanup);

const settings = {
  host: "smtp.example.com",
  port: 587,
  tls: "starttls",
  username: "plotgres",
  from: "Plotgres <p@example.com>",
  allowed_domains: ["example.com"],
};
const delivery: Delivery = {
  id: "d1",
  channel: "email",
  kind: "invitation",
  user: { id: "2", name: "Bo" },
  recipient: "bo@example.com",
  status: "waiting",
  attempts: 2,
  created_at: "2026-01-31T09:00:00Z",
  next_attempt_at: "2026-01-31T09:05:00Z",
  finished_at: null,
  error: "It did not answer in time.",
};

function openAt(path: string, routesOfServer: Record<string, Handler>, role = "administrator") {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "1", name: "Ada", email: "ada@example.com", role }),
    "GET /api/email": () => Response.json({ settings }),
    "GET /api/slack": () => Response.json({ settings: null }),
    "GET /api/sign-in/settings": () => Response.json({ password: true, providers: [] }),
    "GET /api/groups": () => Response.json({ providers: [], groups: [], session_hours: null, unread: [], kept: [] }),
    "GET /api/connections": () =>
      Response.json({
        connections: [
          { id: "c1", name: "Shop", access: "sql" },
          { id: "c2", name: "Stock", access: "sql" },
        ],
      }),
    "GET /api/deliveries": () => Response.json({ deliveries: [], next_before: null }),
    ...routesOfServer,
  });
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
  return server;
}

it("shows the settings, and why messages wait", async () => {
  openAt("/settings", {
    "GET /api/deliveries": () =>
      Response.json({
        deliveries: [delivery, { ...delivery, id: "d2", kind: "of_a_newer_version", status: "sent", error: null }],
        next_before: null,
      }),
  });
  expect(await screen.findByText(/smtp.example.com, port 587/)).toBeDefined();
  expect(screen.getByText(/Set, not shown/)).toBeDefined();
  expect(screen.getByText(/Only at example.com/)).toBeDefined();
  expect(await screen.findByText("It did not answer in time.")).toBeDefined();
  expect(screen.getByText(/2 attempts, next/)).toBeDefined();
  expect(screen.getByText("of a newer version")).toBeDefined();
});

it("tells who gets a message from whose alert it is", async () => {
  const deliveries = [delivery, { ...delivery, id: "d2", kind: "alert", recipient: "cy@example.com" }];
  openAt("/settings", { "GET /api/deliveries": () => Response.json({ deliveries, next_before: null }) });
  expect((await screen.findByRole("row", { name: /^Alert/ })).textContent).toContain("For Bo, cy@example.com");
  expect(screen.getByRole("row", { name: /^Invitation/ }).textContent).toContain("To Bo, bo@example.com");
});

it.each<[string, Partial<Delivery>, number | null]>([
  ["is being sent", { next_attempt_at: null }, 3],
  ["is due", { next_attempt_at: "2026-01-31T08:59:00Z" }, 3],
  ["is tried again soon", { next_attempt_at: "2026-01-31T09:00:20Z" }, 21],
  // Someone can cancel it, or ask for it again.
  ["is tried again in hours", { next_attempt_at: "2026-01-31T12:00:00Z" }, 60],
  [
    "was cancelled, perhaps while it was sent",
    { status: "cancelled", next_attempt_at: null, finished_at: "2026-01-31T08:59:50Z" },
    3,
  ],
  [
    "was cancelled before an attempt",
    { status: "cancelled", attempts: 0, next_attempt_at: null, finished_at: "2026-01-31T08:59:50Z" },
    null,
  ],
  ["was cancelled long ago", { status: "cancelled", next_attempt_at: null, finished_at: "2026-01-31T08:50:00Z" }, null],
  ["was sent", { status: "sent", next_attempt_at: null, finished_at: "2026-01-31T08:59:50Z" }, null],
])("knows when to look again at a message that %s", (_, changes, seconds) => {
  expect(secondsToNextLook({ ...delivery, ...changes }, Date.parse("2026-01-31T09:00:00Z"))).toBe(seconds);
});

it("shows what the SMTP server says about a test", async () => {
  const server = openAt("/settings", {
    "POST /api/email/test": () =>
      Response.json(
        { error: { code: "email_failed", message: "The server refused the user or password: 535 no." } },
        { status: 422 },
      ),
  });
  const button = await screen.findByRole("button", { name: "Send a test to ada@example.com" });
  fireEvent.click(button);
  expect(await screen.findByText("The server refused the user or password: 535 no.")).toBeDefined();
  server.routes["POST /api/email/test"] = () => new Response(null, { status: 204 });
  fireEvent.click(button);
  expect((await screen.findAllByText(/accepted a test message/)).length).toBeGreaterThan(0);
  expect(screen.queryByText("The server refused the user or password: 535 no.")).toBeNull();
});

it("says how to set up email", async () => {
  openAt("/settings", { "GET /api/email": () => Response.json({ settings: null }) });
  expect(await screen.findByText(/Email is not set up/)).toBeDefined();
  expect(screen.queryByRole("button", { name: /Send a test/ })).toBeNull();
});

it("hides the settings from everyone else", async () => {
  openAt("/settings", {}, "editor");
  expect(await screen.findByRole("heading", { name: "Page not found" })).toBeDefined();
});

it("offers a link for a forgotten password only if there is email", async () => {
  const signedOut = (reset: boolean) => ({
    "GET /api/account": signInRequired,
    "GET /api/setup": () => Response.json({ needed: false, password_reset: reset }),
    "POST /api/password-reset": () => new Response(null, { status: 204 }),
  });
  openAt("/", signedOut(false));
  expect(await screen.findByText(/An administrator can give you a link/)).toBeDefined();
  cleanup();
  const server = openAt("/", signedOut(true));
  fireEvent.click(await screen.findByRole("link", { name: "Get a link by email" }));
  fireEvent.input(await screen.findByLabelText("Email"), { target: { value: " bo@example.com " } });
  fireEvent.click(screen.getByRole("button", { name: "Send link" }));
  expect(await screen.findByRole("heading", { name: "Check your email" })).toBeDefined();
  // It must not sound as if there were an account.
  expect(screen.getByText(/^If there is an account for/)).toBeDefined();
  expect(server.sent("POST /api/password-reset")).toEqual([{ email: "bo@example.com" }]);
});

it("lists its sections in the order of the page, and leads to them", async () => {
  // jsdom has no layout.
  const scrolled = vi.fn();
  Element.prototype.scrollIntoView = scrolled;
  // This one arrives last.
  let answer: (response: Response) => void = () => undefined;
  openAt("/settings#messages", {
    "GET /api/email": () =>
      new Promise<Response>((resolve) => {
        answer = resolve;
      }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "On this page" }));
  const names = () =>
    within(screen.getByRole("menu", { name: "On this page" }))
      .getAllByRole("menuitem")
      .map((item) => item.textContent);
  await waitFor(() => {
    expect(names()).toContain("Slack");
  });
  expect(names()).not.toContain("Email");
  answer(Response.json({ settings }));
  await waitFor(() => {
    expect(names()).toContain("Email");
  });
  expect(names()).toEqual(["Sign-in", "Groups at providers", "Email", "Slack", "Messages"]);
  fireEvent.click(screen.getByRole("menuitem", { name: "Email" }));
  expect(document.activeElement).toBe(screen.getByRole("region", { name: "Email" }));
  expect(scrolled.mock.contexts.at(-1)).toBe(document.activeElement);
});
