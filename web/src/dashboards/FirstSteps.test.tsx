import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AccessLevel, ConnectionSummary, DashboardSummary, QuestionSummary } from "../api/types";
import { ConnectionsContext } from "../app/connections";
import { LibraryContext } from "../app/library";
import { personalFolder, topFolder } from "../app/folders";
import { SessionContext } from "../session/session";
import type { Role } from "../shell/navigation";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { DashboardsPage } from "./DashboardsPage";
import { stepsFor } from "./FirstSteps";
import type { Showing } from "./showing";

const unseen: Showing = { seen: false, others: false, dashboard: null, has_access: false };
const ada = { id: "u1", name: "Ada" };
const connection = (access: AccessLevel): ConnectionSummary => ({ id: "c1", name: "Shop", access });
const question = { id: "q1", name: "Orders" } as QuestionSummary;
const dashboard = (has_questions: boolean): DashboardSummary => ({
  id: "d1",
  name: "Sales",
  description: "",
  refresh_seconds: null,
  version: 1,
  created_by: ada,
  owner: ada,
  folder_id: topFolder,
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
  has_questions,
});

afterEach(() => {
  localStorage.clear();
});

describe("the first steps", () => {
  const of = (
    role: Role,
    connections: readonly ConnectionSummary[],
    questions: readonly QuestionSummary[] = [],
    dashboards: readonly DashboardSummary[] = [],
    seen?: boolean,
  ) =>
    stepsFor({
      role,
      connections,
      questions,
      dashboards,
      showing: seen === undefined ? undefined : { ...unseen, seen },
    }).map(({ name, done }) => (done ? `${name} done` : name));

  it("are ticked off by what there is, and go away once all of it is done", () => {
    expect(of("administrator", [])).toEqual(["connect", "ask", "show"]);
    expect(of("administrator", [], [], [], false)).toEqual(["connect", "ask", "show", "share"]);
    expect(of("administrator", [connection("sql")])).toEqual(["connect done", "ask", "show"]);
    expect(of("administrator", [connection("sql")], [question], [dashboard(false)])).toEqual([
      "connect done",
      "ask done",
      "show",
    ]);
    expect(of("administrator", [connection("sql")], [question], [dashboard(true)], true)).toEqual([]);
    expect(of("administrator", [connection("sql")], [question], [dashboard(true)], false)).toEqual([
      "connect done",
      "ask done",
      "show done",
      "share",
    ]);
    // Nothing appears before it is known, only to go away again.
    expect(of("administrator", [connection("sql")], [question], [dashboard(true)])).toEqual([]);
    // What was deleted is to be done again.
    expect(of("administrator", [connection("sql")], [], [dashboard(true)], true)).toEqual([
      "connect done",
      "ask",
      "show done",
      "share done",
    ]);
    // While nobody knows, it does not look as if it were open.
    expect(of("administrator", [connection("sql")], [], [dashboard(true)])).toEqual([
      "connect done",
      "ask",
      "show done",
    ]);
  });

  it("have only what the person may do", () => {
    expect(of("editor", [connection("explore")])).toEqual(["ask", "show"]);
    expect(of("editor", [connection("view")])).toEqual([]);
    expect(of("editor", [connection("view")], [question])).toEqual(["show"]);
    // Whether others looked is only for administrators.
    expect(of("editor", [connection("sql")], [question], [dashboard(true)])).toEqual([]);
    expect(of("viewer", [connection("view")], [question])).toEqual([]);
  });
});

function show(
  dashboards: readonly DashboardSummary[],
  questions: readonly QuestionSummary[] = [question],
  connections = [connection("sql")],
  role: Role = "administrator",
) {
  const loaded = <T,>(data: T) => ({
    data,
    error: undefined,
    loading: false,
    reload: vi.fn(),
    replace: vi.fn(),
    fail: vi.fn(),
  });
  const page = (
    <SessionContext value={testSession({ user: { ...ada, email: "ada@example.com", role } })}>
      <ConnectionsContext value={loaded({ connections })}>
        <LibraryContext
          value={{
            dashboards: loaded({ dashboards }),
            questions: loaded({ questions }),
            folders: loaded({ folders: [] }),
            changes: 0,
          }}
        >
          <ToastProvider>
            <DashboardsPage />
          </ToastProvider>
        </LibraryContext>
      </ConnectionsContext>
    </SessionContext>
  );
  return render(<RouterProvider router={createMemoryRouter([{ path: "/", element: page }])} />);
}

it("offers the next step, and stays away once it is dismissed", async () => {
  serve({ "GET /api/first-steps": () => Response.json(unseen) });
  const { unmount } = show([dashboard(false)]);
  const steps = await screen.findByRole("region", { name: "First steps" });
  expect(
    within(steps)
      .getAllByRole("heading", { level: 3 })
      .map(({ textContent }) => textContent),
  ).toEqual([
    "Connect a database (done)",
    "Ask a question (done)",
    "Put it on a dashboard",
    "Share it with a teammate",
  ]);
  expect(
    within(steps)
      .getAllByRole("link")
      .map((link) => link.getAttribute("href")),
  ).toEqual(["/dashboards/d1/edit"]);
  fireEvent.click(within(steps).getByRole("button", { name: "Hide the first steps" }));
  expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  unmount();
  show([]);
  expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  expect(screen.getByText("No dashboards yet")).toBeDefined();
});

const steps = () => within(screen.getByRole("region", { name: "First steps" }));

it("says what a read-only user is, and where data comes from if there is none yet", async () => {
  serve({ "GET /api/first-steps": () => Response.json(unseen) });
  show([], [], []);
  await screen.findByRole("region", { name: "First steps" });
  expect(steps().getByRole("link", { name: "read-only database user" }).getAttribute("href")).toMatch(
    /security\/#a-read-only-role-for-your-data$/,
  );
  expect(steps().getByRole("link", { name: "Use example data" }).getAttribute("href")).toMatch(
    /getting-started\/#the-example$/,
  );
  expect(steps().getByRole("link", { name: "Import your questions" }).getAttribute("href")).toBe("/import");
  expect(steps().getByText(/Save the question\.$/)).toBeDefined();
});

it("offers the import only to administrators", () => {
  show([], [], [connection("sql")], "editor");
  expect(steps().getByRole("link", { name: "Ask a question" })).toBeDefined();
  expect(steps().queryByRole("link", { name: "Import your questions" })).toBeNull();
});

describe("the step with a teammate", () => {
  const sales = { id: "d1", name: "Sales" };
  it.each([
    ["nobody else has an account", unseen, "Add a user", "/users", /^Nobody else has an account yet/],
    [
      "the dashboard is private",
      { ...unseen, others: true },
      "Share Sales",
      "/dashboards/d1",
      /^Sales is in your personal folder, so only administrators can open it/,
    ],
    [
      "they have no access",
      { ...unseen, others: true, dashboard: sales },
      "Give access",
      "/dashboards/d1",
      /^Nobody else has access to the data of Sales/,
    ],
    [
      "they only need the address",
      { ...unseen, others: true, dashboard: sales, has_access: true },
      "Share Sales",
      "/dashboards/d1",
      /^Send a teammate the address of Sales/,
    ],
  ] as const)("offers what is missing: %s", async (_, answer, action, path, text) => {
    serve({ "GET /api/first-steps": () => Response.json(answer) });
    show([{ ...dashboard(true), folder_id: answer.dashboard === null ? personalFolder : topFolder }]);
    expect((await screen.findByRole("link", { name: action })).getAttribute("href")).toBe(path);
    expect(steps().getByText(text)).toBeDefined();
    fireEvent.click(steps().getByRole("button", { name: "I work alone" }));
    expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  });

  it("does not call a dashboard private that is in a team folder", async () => {
    serve({ "GET /api/first-steps": () => Response.json({ ...unseen, others: true }) });
    show([dashboard(true)]); // Its question went to the archive since the list was loaded.
    expect(await screen.findByText(/^No dashboard in a team folder shows a question now/)).toBeDefined();
  });

  it("stays ticked off if an earlier step is undone after somebody saw a dashboard", async () => {
    serve({ "GET /api/first-steps": () => Response.json({ ...unseen, seen: true }) });
    show([dashboard(false)]);
    await screen.findByRole("region", { name: "First steps" });
    expect(
      steps()
        .getAllByRole("heading", { level: 3 })
        .map(({ textContent }) => textContent),
    ).toEqual([
      "Connect a database (done)",
      "Ask a question (done)",
      "Put it on a dashboard",
      "Share it with a teammate (done)",
    ]);
  });

  it("does not advise to move a private dashboard that shows nothing", async () => {
    serve({ "GET /api/first-steps": () => Response.json({ ...unseen, others: true }) });
    show([
      { ...dashboard(false), name: "Old", folder_id: personalFolder },
      { ...dashboard(true), id: "d2" },
    ]);
    expect(await screen.findByText(/^No dashboard in a team folder shows a question now/)).toBeDefined();
    expect(screen.queryByText(/Old is in your personal folder/)).toBeNull();
  });

  it("is left out if the server cannot say how far it is", async () => {
    serve({});
    show([dashboard(false)]);
    expect(await screen.findByRole("heading", { name: "Put it on a dashboard" })).toBeDefined();
    expect(steps().queryByRole("heading", { name: /^Share it/ })).toBeNull();
  });

  it("is over once somebody saw a dashboard", async () => {
    const { sent } = serve({ "GET /api/first-steps": () => Response.json({ ...unseen, seen: true }) });
    show([dashboard(true)]);
    await waitFor(() => {
      expect(sent("GET /api/first-steps")).toHaveLength(1);
    });
    await act(async () => {
      await Promise.resolve();
    });
    expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  });

  it("is not asked for by an editor, who may not know what others looked at", () => {
    const { sent } = serve({});
    show([dashboard(true)], [question], [connection("sql")], "editor");
    expect(sent("GET /api/first-steps")).toEqual([]);
    expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  });
});

it("says to a new person without access who can give it", () => {
  show([], [], [], "viewer");
  expect(
    screen.getByText(
      "Nobody has created a dashboard yet. You do not have access to any connection yet. Ask an administrator for it.",
    ),
  ).toBeDefined();
});
