import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { HistoryEntry } from "../api/types";
import { ConnectionsContext } from "../app/connections";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { HistoryDialog } from "./HistoryDialog";

const connections = [
  { id: "c1", name: "Shop", access: "sql" as const },
  { id: "c2", name: "Support", access: "sql" as const },
];
const entry = (id: string, sql: string | null): HistoryEntry => ({
  id,
  sql,
  sql_cut: false,
  user: { id: "u1", name: "Ada" },
  status: "succeeded",
  sqlstate: null,
  started_at: "2026-01-31T12:00:00Z",
  duration_ms: 5,
  row_count: 1,
  kind: "sql",
  connection: { id: "c1", name: "Shop" },
  question: null,
  question_version: null,
  scheduled: false,
  public: false,
});

const asked: string[] = [];
let answers: Record<string, { executions: HistoryEntry[]; next_before: string | null }>;

beforeEach(() => {
  vi.useFakeTimers();
  asked.length = 0;
  answers = { "/api/executions": { executions: [entry("1", "select 1"), entry("2", null)], next_before: null } };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) => {
      asked.push(path);
      return Promise.resolve(Response.json(answers[path] ?? { executions: [], next_before: null }));
    }),
  );
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const settle = () =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(400);
  });
const type = (text: string) => {
  fireEvent.change(screen.getByRole("searchbox", { name: "Search SQL and questions" }), { target: { value: text } });
};

async function open(items = connections) {
  const resource = {
    data: { connections: items },
    error: undefined,
    loading: false,
    reload: vi.fn(),
    replace: vi.fn(),
    fail: vi.fn(),
  };
  const onClose = vi.fn();
  render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <ConnectionsContext value={resource}>
          <HistoryDialog open onClose={onClose} onChoose={vi.fn()} />
        </ConnectionsContext>
      </SessionContext>
    </ToastProvider>,
  );
  await settle();
  return { onClose };
}

it("asks the server once somebody stopped typing, and goes on in older queries", async () => {
  await open();
  expect(screen.getAllByRole("listitem")).toHaveLength(1);
  answers["/api/executions?q=a%26b"] = { executions: [], next_before: "t_1" };
  answers["/api/executions?q=a%26b&before=t_1"] = { executions: [entry("9", "select a&b")], next_before: null };
  type("a");
  type(" a&b ");
  await settle();
  expect(asked).toEqual(["/api/executions", "/api/executions?q=a%26b"]);
  expect(screen.getByText(/An older one might/)).toBeDefined();
  fireEvent.click(screen.getByRole("button", { name: "Show older ones" }));
  await settle();
  expect(screen.getByRole("listitem").textContent).toContain("select a&b");
  expect(screen.queryByText("Nothing found")).toBeNull();
});

it("shows what ran on one connection, and says if there is nothing", async () => {
  await open();
  fireEvent.change(screen.getByLabelText("Connection"), { target: { value: "c2" } });
  await settle();
  expect(asked.at(-1)).toBe("/api/executions?connection_id=c2");
  expect(screen.getByText(/None of your queries matches/)).toBeDefined();
  type("x".repeat(300));
  await settle();
  expect(asked.at(-1)).toBe(`/api/executions?q=${"x".repeat(200)}&connection_id=c2`);
  type("");
  fireEvent.change(screen.getByLabelText("Connection"), { target: { value: "" } });
  await settle();
  expect(screen.getAllByRole("listitem")).toHaveLength(1);
});

it("offers no choice of a connection if there is only one", async () => {
  await open(connections.slice(0, 1));
  expect(screen.queryByLabelText("Connection")).toBeNull();
});

it("closes with a click outside after somebody chose a connection, because nothing is lost", async () => {
  const { onClose } = await open();
  fireEvent.input(screen.getByLabelText("Connection"), { target: { value: "c2" } });
  await settle();
  const dialog = screen.getByRole("dialog", { name: "Your recent queries" });
  // Dialogs have no size in these tests, so this is outside.
  fireEvent.pointerDown(dialog, { clientX: 5, clientY: 5 });
  fireEvent.click(dialog, { clientX: 5, clientY: 5 });
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(onClose).toHaveBeenCalledOnce();
});
