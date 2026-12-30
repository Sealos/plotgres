import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { routes as pages } from "../routes";
import { sendUntil } from "../test/events";
import { type Handler, serve, signInRequired } from "../test/server";

const ada = { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" };
const refusal = (code: string, status = 403) =>
  Response.json({ error: { code, message: `Refused: ${code}` } }, { status });
const setup = { secret: "ABCDEFGH", address: "otpauth://totp/x?secret=ABCDEFGH", ticket: "T1" };

function start(path: string, more: Record<string, Handler>, signedIn = false) {
  const state = { signedIn };
  const server = serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/sign-in": () => Response.json({ password: true, providers: [] }),
    "GET /api/account": () => (state.signedIn ? Response.json(ada) : signInRequired()),
    "GET /api/account/sessions": () => Response.json({ sessions: [] }),
    "GET /api/connections": () => Response.json({ connections: [] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/folders": () => Response.json({ folders: [] }),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: [path] })} />);
  return { state, ...server };
}

const type = (label: string, value: string) => {
  fireEvent.input(screen.getByLabelText(label), { target: { value } });
};
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const appCode = "Code from your authenticator app";
const session = "POST /api/session";

async function enterPassword() {
  await screen.findByLabelText("Password");
  type("Email", "ada@example.com");
  type("Password", "secret words");
  press("Sign in");
}

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});

it("asks for the code after the password, and sends both", async () => {
  const { sent } = start("/", {
    [session]: (body) => {
      const { code } = body as { code?: string };
      return code === undefined
        ? refusal("second_factor_required")
        : code === "123456"
          ? Response.json(ada)
          : refusal("wrong_code");
    },
  });
  await enterPassword();
  await screen.findByRole("heading", { name: "Enter your code" });
  type(appCode, "000000");
  press("Sign in");
  expect(await screen.findByText("Refused: wrong_code")).toBeDefined();
  type(appCode, "123456");
  press("Sign in");
  await waitFor(() => {
    expect(screen.queryByRole("heading", { name: "Enter your code" })).toBeNull();
  });
  expect(sent(session).at(-1)).toEqual({ email: "ada@example.com", password: "secret words", code: "123456" });
});

it("takes a recovery code, and goes back when the password is wrong by now", async () => {
  const { sent } = start("/", {
    [session]: (body) =>
      "code" in (body as object) ? refusal("invalid_credentials", 401) : refusal("second_factor_required"),
  });
  await enterPassword();
  await screen.findByLabelText(appCode);
  press("Use a recovery code");
  type("Recovery code", "abcd-efgh");
  press("Sign in");
  expect(await screen.findByText("Refused: invalid_credentials")).toBeDefined();
  expect(screen.getByLabelText("Password")).toBeDefined();
  expect(sent(session).at(-1)).toMatchObject({ code: "abcd-efgh" });
});

it("sets up an app where it is required, and shows the recovery codes before anything else", async () => {
  const { sent } = start("/", {
    [session]: (body) =>
      "ticket" in (body as object)
        ? Response.json({ ...ada, recovery_codes: ["aaaa-bbbb", "cccc-dddd"] })
        : refusal("second_factor_setup_required"),
    "POST /api/second-factor": () => Response.json(setup),
  });
  await enterPassword();
  await screen.findByRole("heading", { name: "Set up two-factor authentication" });
  expect(screen.getByText("ABCD EFGH")).toBeDefined();
  expect(await screen.findByRole("img", { name: "QR code for the authenticator app" })).toBeDefined();
  type("Code that the app shows", "123456");
  press("Turn on");
  await screen.findByRole("heading", { name: "Store your recovery codes" });
  expect(sent(session).at(-1)).toEqual({
    email: "ada@example.com",
    password: "secret words",
    code: "123456",
    ticket: "T1",
  });
  expect(screen.getByText("cccc-dddd")).toBeDefined();
  press("Continue");
  expect(screen.getByText("Store them first. They are not shown again.")).toBeDefined();
  fireEvent.click(screen.getByLabelText("I have stored the codes"));
  press("Continue");
  await waitFor(() => {
    expect(screen.queryByText("cccc-dddd")).toBeNull();
  });
});

it("keeps the recovery codes on the screen when somebody comes back to the tab", async () => {
  const { state, routes } = start(
    "/account",
    {
      "GET /api/account/identities": () =>
        Response.json({ password: true, has_password: true, providers: [], identities: [] }),
      [session]: (body) => {
        if (!("ticket" in (body as object))) {
          return refusal("second_factor_setup_required");
        }
        state.signedIn = true;
        return Response.json({ ...ada, recovery_codes: ["aaaa-bbbb"] });
      },
      "POST /api/second-factor": () => Response.json(setup),
    },
    true,
  );
  await screen.findByRole("heading", { name: "Your account" });
  state.signedIn = false;
  await sendUntil(
    () => new Event("focus"),
    () => screen.getByRole("dialog", { name: "Your session has ended" }),
  );
  const again = within(screen.getByRole("dialog", { name: "Your session has ended" }));
  fireEvent.input(again.getByLabelText("Password"), { target: { value: "secret words" } });
  fireEvent.click(again.getByRole("button", { name: "Sign in" }));
  fireEvent.input(await again.findByLabelText("Code that the app shows"), { target: { value: "123456" } });
  fireEvent.click(again.getByRole("button", { name: "Turn on" }));
  await again.findByText("aaaa-bbbb");
  // For example from the password manager. The session is there, but the codes are not stored yet.
  const asked = vi.fn(() => Response.json(ada));
  routes["GET /api/account"] = asked;
  fireEvent.focus(window);
  expect(asked).not.toHaveBeenCalled();
  expect(again.getByText("aaaa-bbbb")).toBeDefined();
  fireEvent.click(again.getByLabelText("I have stored the codes"));
  fireEvent.click(again.getByRole("button", { name: "Continue" }));
  await waitFor(() => {
    expect(screen.queryByText("aaaa-bbbb")).toBeNull();
  });
});

it("replaces the app of an account only with a code of the present one", async () => {
  const path = "/api/account/second-factor";
  const own = {
    password: true,
    has_password: true,
    providers: [],
    identities: [],
    second_factor: { since: "2026-12-01T12:00:00Z", recovery_codes: 1, required: true },
  };
  const { sent } = start(
    "/account",
    {
      "GET /api/account/identities": () => Response.json(own),
      [`POST ${path}`]: () => Response.json(setup),
      [`PUT ${path}`]: () => Response.json({ recovery_codes: ["aaaa-bbbb"] }),
    },
    true,
  );
  expect(await screen.findByText(/You have 1 recovery code left/)).toBeDefined();
  // It is required, so it can only be replaced.
  expect(screen.queryByRole("button", { name: "Turn off" })).toBeNull();
  press("Set up again");
  type("Your password", "secret words");
  press("Continue");
  expect(screen.getByText("Enter a code.")).toBeDefined();
  type(appCode, "111111");
  press("Continue");
  await screen.findByLabelText("Code that the app shows");
  expect(sent(`POST ${path}`)).toEqual([{ password: "secret words", code: "111111" }]);
  type("Code that the app shows", "222222");
  press("Turn on");
  expect(screen.queryByRole("button", { name: "Close" })).toBeNull(); // The codes are on their way.
  expect(await screen.findByText("aaaa-bbbb")).toBeDefined();
  expect(screen.queryByRole("button", { name: "Close" })).toBeNull(); // They are not shown again.
  expect(sent(`PUT ${path}`)).toEqual([{ ticket: "T1", code: "222222" }]);
});

it("connects a provider only with a code too", async () => {
  const connect = "POST /api/account/identities/google";
  const { sent } = start(
    "/account",
    {
      "GET /api/account/identities": () =>
        Response.json({
          password: true,
          has_password: true,
          providers: [{ id: "google", name: "Google", can_connect: true }],
          identities: [],
          second_factor: { since: "2026-12-01T12:00:00Z", recovery_codes: 9, required: false },
        }),
      [connect]: () => refusal("wrong_code"),
    },
    true,
  );
  fireEvent.click(await screen.findByRole("button", { name: /Connect/ }));
  type("Your password in Plotgres", "secret words");
  press("Go to Google");
  expect(screen.getByText("Enter a code.")).toBeDefined();
  type(appCode, "123456");
  press("Go to Google");
  expect(await screen.findByText("Refused: wrong_code")).toBeDefined();
  expect(sent(connect)).toEqual([{ password: "secret words", code: "123456" }]);
});

it("asks for a code for a new token as soon as two-factor authentication is on", async () => {
  let hasFactor = false;
  start(
    "/account",
    {
      "GET /api/account/identities": () =>
        Response.json({
          password: true,
          has_password: true,
          providers: [],
          identities: [],
          second_factor: {
            since: hasFactor ? "2026-12-01T12:00:00Z" : null,
            recovery_codes: hasFactor ? 10 : 0,
            required: false,
          },
        }),
      "GET /api/account/tokens": () =>
        Response.json({
          enabled: true,
          mcp: false,
          application_hosts: [],
          max_days: 90,
          needs_password: true,
          needs_code: hasFactor,
          tokens: [],
        }),
      "POST /api/account/second-factor": () => Response.json(setup),
      "PUT /api/account/second-factor": () => {
        hasFactor = true;
        return Response.json({ recovery_codes: ["aaaa-bbbb"] });
      },
    },
    true,
  );
  fireEvent.click(await screen.findByRole("button", { name: "Set up an app" }));
  type("Your password", "secret words");
  press("Continue");
  fireEvent.input(await screen.findByLabelText("Code that the app shows"), { target: { value: "222222" } });
  press("Turn on");
  await screen.findByText("aaaa-bbbb");
  fireEvent.click(screen.getByLabelText("I have stored the codes"));
  press("Continue");
  await screen.findByText(/You have 10 recovery codes left/);
  fireEvent.click(await screen.findByRole("button", { name: "New token" }));
  expect(await screen.findByLabelText(appCode)).toBeDefined();
});
