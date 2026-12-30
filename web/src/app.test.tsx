import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { routes } from "./routes";

function renderAt(path: string) {
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
}

const ready = () => Promise.resolve(Response.json({ status: "ready" }));
const failure = (code: string) => () => Promise.resolve(Response.json({ error: { code } }, { status: 503 }));
const json = (body: string, type: string) => () =>
  Promise.resolve(new Response(body, { headers: { "Content-Type": type } }));
const databaseDown = failure("database_unavailable");

afterEach(cleanup);

describe("status page", () => {
  it.each([
    ["Ready", ready],
    ["Not ready", databaseDown],
    ["Starting", failure("starting")],
    ["Ready", json('{"status":"ready"}', "application/json; charset=utf-8")],
    ["Unreachable", json('{"status":"ok"}', "application/json")],
    ["Unreachable", json("null", "application/json")],
    ["Unreachable", json("<html>", "application/json")],
    ["Unreachable", json("<html>Sign in</html>", "text/html")],
    ["Unreachable", () => Promise.resolve(new Response("Bad gateway", { status: 502 }))],
    ["Unreachable", () => Promise.resolve(new Response("Unavailable", { status: 503 }))],
    ["Unreachable", () => Promise.reject(new TypeError("Failed to fetch"))],
  ])("shows %s", async (title, response) => {
    vi.stubGlobal("fetch", vi.fn(response));
    renderAt("/status");
    expect(await screen.findByText(title)).toBeDefined();
  });

  it("checks again on request", async () => {
    const fetch = vi.fn(databaseDown);
    vi.stubGlobal("fetch", fetch);
    renderAt("/status");
    await screen.findByText("Not ready");

    fetch.mockImplementation(ready);
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText("Ready")).toBeDefined();
  });
});

describe("the session", () => {
  const ada = { id: "1", name: "Ada", email: "ada@example.com", role: "viewer" };
  const refused = () =>
    Response.json({ error: { code: "sign_in_required", message: "Sign in to continue." } }, { status: 401 });

  /** Answers like the server. `state` can change while the page is open. */
  function serve(state: { signedIn: boolean; needsSetup?: boolean }) {
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, { method = "GET" }: RequestInit = {}) => {
        const answer = () => {
          switch (`${method} ${path}`) {
            case "GET /api/setup":
              return Response.json({ needed: state.needsSetup === true });
            case "POST /api/session":
            case "POST /api/setup":
              state.signedIn = true;
              return Response.json(ada);
            case "DELETE /api/session":
              state.signedIn = false;
              return new Response(null, { status: 204 });
          }
          if (!state.signedIn) {
            return refused();
          }
          return Response.json(
            { "/api/account": ada, "/api/connections": { connections: [] } }[path] ?? { dashboards: [], questions: [] },
          );
        };
        return Promise.resolve(answer());
      }),
    );
  }
  const signIn = async () => {
    fireEvent.input(await screen.findByLabelText("Email"), { target: { value: "ada@example.com" } });
    fireEvent.input(screen.getByLabelText("Password"), { target: { value: "secret" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
  };

  it("starts with the setup of a new instance", async () => {
    serve({ signedIn: false, needsSetup: true });
    renderAt("/");
    expect(await screen.findByRole("heading", { name: "Set up Plotgres" })).toBeDefined();
  });

  it("leads to the wanted page after signing in, and to the first one after signing out", async () => {
    serve({ signedIn: false });
    renderAt("/questions");
    await screen.findByRole("heading", { name: "Sign in" });
    await signIn();
    expect(await screen.findByRole("heading", { name: "Questions" })).toBeDefined();
    // Effects can run a moment after what they belong to appears.
    await waitFor(() => {
      expect(document.title).toBe("Questions - Plotgres");
    });

    fireEvent.click(screen.getByRole("button", { name: /^Account/ }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));
    await screen.findByRole("heading", { name: "Sign in" });
    await signIn();
    expect(await screen.findByRole("heading", { name: "Dashboards" })).toBeDefined();
  });

  it("keeps the page behind the sign-in when the session ends", async () => {
    const state = { signedIn: true };
    serve(state);
    renderAt("/questions");
    await screen.findByRole("heading", { name: "Questions" });
    state.signedIn = false;
    fireEvent.click(screen.getByRole("link", { name: "Dashboards" }));
    const dialog = await screen.findByRole("dialog", { name: "Your session has ended" });
    expect(screen.getByRole("heading", { name: "Dashboards" })).toBeDefined();
    fireEvent.input(screen.getByLabelText("Password"), { target: { value: "secret" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    // What failed meanwhile is loaded again.
    expect(await screen.findByText("No dashboards yet")).toBeDefined();
    expect(dialog.hasAttribute("open")).toBe(false);
  });

  it("follows another tab in which someone else signed in", async () => {
    serve({ signedIn: true });
    sessionStorage.setItem("plotgres.draft.1.new", "{}");
    renderAt("/questions");
    await screen.findByRole("heading", { name: "Questions" });
    const before = fetch;
    vi.stubGlobal(
      "fetch",
      vi.fn((path: string, options?: RequestInit) =>
        path === "/api/account"
          ? Promise.resolve(Response.json({ ...ada, id: "2", name: "Bo" }))
          : before(path, options),
      ),
    );
    await waitFor(() => {
      // Again each time, because the page may not listen yet.
      fireEvent.focus(window);
      expect(screen.getByRole("button", { name: /^Account: ?Bo/ })).toBeDefined();
    });
    expect(sessionStorage.getItem("plotgres.draft.1.new")).toBeNull();
  });

  it("shows a page for unknown addresses", async () => {
    serve({ signedIn: true });
    renderAt("/nowhere");
    expect(await screen.findByRole("heading", { name: "Page not found" })).toBeDefined();
  });

  it("explains that the server does not answer", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.reject(new TypeError("Failed to fetch"))),
    );
    renderAt("/");
    expect(await screen.findByText(/Plotgres does not answer/)).toBeDefined();
    serve({ signedIn: false });
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeDefined();
  });
});

it("has no component gallery in production", async () => {
  vi.resetModules();
  vi.stubEnv("DEV", false);
  const production = await import("./routes");
  expect(JSON.stringify(production.routes)).not.toContain("gallery");
  vi.unstubAllEnvs();
});
