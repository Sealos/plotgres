import { fireEvent, render, screen, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { AccessLevel, ConnectionSummary, DashboardSummary, QuestionSummary } from "../api/types";
import { ConnectionsContext } from "../app/connections";
import { LibraryContext } from "../app/library";
import { topFolder } from "../app/folders";
import { SessionContext } from "../session/session";
import type { Role } from "../shell/navigation";
import { testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { DashboardsPage } from "./DashboardsPage";
import { stepsFor } from "./FirstSteps";

const ada = { id: "u1", name: "Ada" };
const connection = (access: AccessLevel): ConnectionSummary => ({ id: "c1", name: "Shop", access });
const question = { id: "q1", name: "Orders" } as QuestionSummary;
const dashboard = (has_questions: boolean): DashboardSummary => ({
  id: "d1", name: "Sales", description: "", refresh_seconds: null, version: 1, created_by: ada, owner: ada, folder_id: topFolder, tags: [], updated_at: "2026-01-31T12:00:00Z", has_questions,
});

afterEach(() => { localStorage.clear(); });

describe("the first steps", () => {
  const of = (role: Role, connections: readonly ConnectionSummary[], questions: readonly QuestionSummary[] = [], dashboards: readonly DashboardSummary[] = []) =>
    stepsFor({ role, connections, questions, dashboards }).map(({ name, done }) => (done ? `${name} done` : name));

  it("are ticked off by what there is, and go away once all of it is done", () => {
    expect(of("administrator", [])).toEqual(["connect", "ask", "show"]);
    expect(of("administrator", [connection("sql")])).toEqual(["connect done", "ask", "show"]);
    expect(of("administrator", [connection("sql")], [question], [dashboard(false)])).toEqual(["connect done", "ask done", "show"]);
    expect(of("administrator", [connection("sql")], [question], [dashboard(true)])).toEqual([]);
    // What was deleted is to be done again.
    expect(of("administrator", [connection("sql")], [], [dashboard(true)])).toEqual(["connect done", "ask", "show done"]);
  });

  it("have only what the person may do", () => {
    expect(of("editor", [connection("explore")])).toEqual(["ask", "show"]);
    expect(of("editor", [connection("view")])).toEqual([]);
    expect(of("editor", [connection("view")], [question])).toEqual(["show"]);
    expect(of("viewer", [connection("view")], [question])).toEqual([]);
  });
});

function show(dashboards: readonly DashboardSummary[], questions: readonly QuestionSummary[] = [question]) {
  const loaded = <T,>(data: T) => ({ data, error: undefined, loading: false, reload: vi.fn(), replace: vi.fn(), fail: vi.fn() });
  const page = (
      <SessionContext value={testSession({ user: { ...ada, email: "ada@example.com", role: "administrator" } })}>
        <ConnectionsContext value={loaded({ connections: [connection("sql")] })}>
          <LibraryContext value={{ dashboards: loaded({ dashboards }), questions: loaded({ questions }), folders: loaded({ folders: [] }), changes: 0 }}>
            <ToastProvider><DashboardsPage /></ToastProvider>
          </LibraryContext>
        </ConnectionsContext>
      </SessionContext>
  );
  return render(<RouterProvider router={createMemoryRouter([{ path: "/", element: page }])} />);
}

it("offers the next step, and stays away once it is dismissed", () => {
  const { unmount } = show([dashboard(false)]);
  const steps = screen.getByRole("region", { name: "First steps" });
  expect(within(steps).getAllByRole("heading", { level: 3 }).map(({ textContent }) => textContent)).toEqual([
    "Connect a database (done)", "Ask a question (done)", "Put it on a dashboard",
  ]);
  expect(within(steps).getAllByRole("link").map((link) => link.getAttribute("href"))).toEqual(["/dashboards/d1/edit"]);
  fireEvent.click(within(steps).getByRole("button", { name: "Hide the first steps" }));
  expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  unmount();
  show([]);
  expect(screen.queryByRole("region", { name: "First steps" })).toBeNull();
  expect(screen.getByText("No dashboards yet")).toBeDefined();
});
