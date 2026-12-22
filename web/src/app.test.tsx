import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import { routes } from "./routes";

function renderAt(path: string) {
  render(<RouterProvider router={createMemoryRouter(routes, { initialEntries: [path] })} />);
}

const ready = () => Promise.resolve(Response.json({ status: "ready" }));
const failure = (code: string) => () =>
  Promise.resolve(Response.json({ error: { code } }, { status: 503 }));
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
    renderAt("/");
    expect(await screen.findByText(title)).toBeDefined();
  });

  it("checks again on request", async () => {
    const fetch = vi.fn(databaseDown);
    vi.stubGlobal("fetch", fetch);
    renderAt("/");
    await screen.findByText("Not ready");

    fetch.mockImplementation(ready);
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(await screen.findByText("Ready")).toBeDefined();
  });
});

it("shows a page for unknown addresses", () => {
  renderAt("/nowhere");
  expect(screen.getByRole("heading", { name: "Page not found" })).toBeDefined();
});

it("has no component gallery in production", async () => {
  vi.resetModules();
  vi.stubEnv("DEV", false);
  const production = await import("./routes");
  expect(JSON.stringify(production.routes)).not.toContain("gallery");
  vi.unstubAllEnvs();
});
