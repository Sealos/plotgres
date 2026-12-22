import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { createMemoryRouter, MemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Card, Dashboard } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { rebase, toDashboardInput, toEdited } from "./cards";
import { DashboardEditor } from "./DashboardEditor";
import { toDashboardDraft } from "./draft";
import { DashboardView } from "./DashboardView";
import { useAutoRefresh } from "./useAutoRefresh";
import { askedBy, maxRetries, parallelCards, useCardRuns } from "./useCardRuns";

const session = testSession();
const Signed = ({ children }: { children: ReactNode }) => <SessionContext value={session}>{children}</SessionContext>;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const place = { x: 0, y: 0, width: 6, height: 4 };
const about = askedBy(testQuestion());
const ready: Card = { ...place, id: "a", kind: "question", status: "ready", title: "", question: testQuestion() };
const text: Card = { ...place, id: "t", y: 4, kind: "text", status: "ready", title: "", body: "Only <b>paid</b> orders" };
const hidden: Card = { ...place, id: "h", x: 6, kind: "question", status: "no_access" };
const deleted: Card = { ...place, id: "d", x: 6, y: 4, kind: "question", status: "question_deleted" };

describe("running cards", () => {
  it("runs only a few at once, and one that fails does not stop the others", async () => {
    const waiting: ((response: Response) => void)[] = [];
    vi.stubGlobal("fetch", vi.fn(() => new Promise<Response>((resolve) => { waiting.push(resolve); })));
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const jobs = Array.from({ length: 7 }, (_, index) => ({ key: String(index), path: `/${String(index)}`, body: {}, question: testQuestion() }));
    act(() => { result.current.start(jobs); });
    expect(waiting).toHaveLength(parallelCards);
    expect(result.current.running).toBe(true);

    for (let index = 0; index < jobs.length; index++) {
      await waitFor(() => { expect(waiting.length).toBeGreaterThan(index); });
      await act(async () => {
        waiting[index]?.(index === 2 ? new Response("Bad gateway", { status: 502 }) : ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]));
        await Promise.resolve();
      });
    }
    await waitFor(() => { expect(result.current.running).toBe(false); });
    expect([...result.current.runs.values()].map(({ execution }) => execution.state)).toEqual(
      jobs.map((_, index) => (index === 2 ? "failed" : "succeeded")),
    );
  });

  const busy = (limit: string) => ndjson([
    { row_count: 0, duration_ms: 0, truncated: false, error: { code: "too_many_queries", message: "Try again shortly.", limit } },
  ]);
  const jobsOf = (count: number) => Array.from({ length: count }, (_, index) => ({ key: String(index), path: `/${String(index)}`, body: {}, question: testQuestion() }));
  const good = () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]);

  it("tries a card again once another one has made room", async () => {
    const asked: string[] = [];
    const answers: ((response: Response) => void)[] = [];
    vi.stubGlobal("fetch", vi.fn((path: string) => new Promise<Response>((resolve) => { asked.push(path); answers.push(resolve); })));
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const answer = (index: number, response: Response) => act(async () => { answers[index]?.(response); await new Promise((resolve) => setTimeout(resolve)); });
    act(() => { result.current.start(jobsOf(4)); });
    await answer(2, busy("principal_connection"));
    // It would only wait again, and so would the fourth.
    expect(asked).toEqual(["/0", "/1", "/2"]);
    expect(result.current.runs.get("2")).toMatchObject({ refreshing: true, execution: { state: "running" } });
    await answer(0, good());
    expect(asked).toEqual(["/0", "/1", "/2", "/2", "/3"]);
    for (const index of [1, 3, 4]) {
      await answer(index, good());
    }
    expect(result.current.running).toBe(false);
    expect([...result.current.runs.values()].map(({ execution }) => execution.state)).toEqual(Array(4).fill("succeeded"));
  });

  it("gives up after some tries, and at once if other people have the places", async () => {
    let limit = "principal_connection";
    const fetched = vi.fn(() => Promise.resolve(busy(limit)));
    vi.stubGlobal("fetch", fetched);
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    act(() => { result.current.start(jobsOf(1)); });
    await waitFor(() => { expect(result.current.running).toBe(false); });
    expect(result.current.runs.get("0")?.execution).toMatchObject({ state: "failed", error: { code: "too_many_queries" } });
    expect(fetched).toHaveBeenCalledTimes(maxRetries + 1);

    fetched.mockClear();
    limit = "connection";
    act(() => { result.current.start(jobsOf(1)); });
    await waitFor(() => { expect(result.current.running).toBe(false); });
    expect(fetched).toHaveBeenCalledTimes(1);
  });

  it("keeps the last answer while it refreshes", async () => {
    vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]))));
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const job = { key: "a", path: "/a", body: {}, question: testQuestion() };
    act(() => { result.current.start([job]); });
    expect(result.current.runs.get("a")).toMatchObject({ refreshing: true, execution: { state: "running" } });
    await waitFor(() => { expect(result.current.running).toBe(false); });
    act(() => { result.current.start([job]); });
    expect(result.current.runs.get("a")).toMatchObject({ refreshing: true, execution: { state: "succeeded" } });
    await waitFor(() => { expect(result.current.running).toBe(false); });
  });
});

it("refreshes again after each refresh, but not while it runs or nobody looks", () => {
  vi.useFakeTimers();
  const refresh = vi.fn();
  const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  const { rerender } = renderHook(({ busy }) => { useAutoRefresh({ seconds: 10, busy, refresh }); }, { wrapper: Signed, initialProps: { busy: true } });
  vi.advanceTimersByTime(60_000);
  expect(refresh).not.toHaveBeenCalled();

  rerender({ busy: false });
  vi.advanceTimersByTime(10_000);
  expect(refresh).toHaveBeenCalledTimes(1);

  rerender({ busy: true });
  rerender({ busy: false });
  visibility.mockReturnValue("hidden");
  vi.advanceTimersByTime(60_000);
  expect(refresh).toHaveBeenCalledTimes(1);
  visibility.mockReturnValue("visible");
  document.dispatchEvent(new Event("visibilitychange"));
  expect(refresh).toHaveBeenCalledTimes(2);
});

it("shows every card, also what cannot be shown", () => {
  const runs = new Map([["a", { about, question: testQuestion(), refreshing: false, execution: { state: "failed" as const, error: { message: "division by zero" } } }]]);
  render(<MemoryRouter><DashboardView cards={[deleted, text, hidden, ready]} runs={runs} /></MemoryRouter>);
  // In reading order, whatever the order of the answer.
  expect(screen.getAllByRole("region").map((card) => card.getAttribute("aria-label"))).toEqual(["Orders", "No access", "Text", "Question deleted"]);
  expect(screen.getByText("division by zero")).toBeDefined();
  // Never as HTML.
  expect(screen.getByText("Only <b>paid</b> orders")).toBeDefined();
});

describe("saving a dashboard", () => {
  const details = { name: "Sales", description: "", refresh_seconds: null };
  const cards = [ready, text, hidden].map(toEdited);

  it("sends only the place of cards that this person cannot see", () => {
    expect(toDashboardInput(details, cards, 2)).toEqual({
      ...details,
      version: 2,
      cards: [
        { ...place, id: "a", title: "" },
        { ...place, y: 4, id: "t", title: "", body: "Only <b>paid</b> orders" },
        { ...place, x: 6, id: "h" },
      ],
    });
  });

  it("keeps nothing of how a question is made in the browser", () => {
    const definition = {
      source: { alias: "orders", schema: "public", table: "orders" }, columns: [{ aggregate: "count" as const }],
      filters: [{ alias: "orders", column: "city", operator: "equals" as const, operands: ["Rome"] }],
    };
    const built = toEdited({ ...ready, id: "b", question: testQuestion({ kind: "builder", definition }) });
    const kept = JSON.stringify(toDashboardDraft(details, [...cards, built], 2));
    expect(kept).toContain('"kind":"builder"');
    expect(kept).not.toMatch(/Rome|select 1|definition/);
  });

  it("adds again what someone else removed, if it is saved over a newer version", () => {
    const newest = { cards: [text] } as unknown as Dashboard;
    expect(toDashboardInput(details, rebase(cards, newest), 3).cards).toEqual([
      { ...place, kind: "question", question_id: "q1", title: "" },
      { ...place, y: 4, id: "t", title: "", body: "Only <b>paid</b> orders" },
    ]);
  });
});

describe("editing a dashboard", () => {
  const dashboard: Dashboard = {
    id: "d1", name: "Sales", description: "", refresh_seconds: null, version: 1,
    created_by: { id: "u1", name: "Ada" }, updated_at: "", cards: [text],
  };
  /** Browsers ask before the page is left if the event is prevented. */
  const asks = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }));
  const press = (name: string) => { fireEvent.click(screen.getByRole("button", { name })); };

  it("asks before it is left only if something would be lost", () => {
    const element = (
      <DashboardEditor
        dashboard={dashboard} newest={dashboard} runs={new Map()}
        onRun={vi.fn()} onStop={vi.fn()} onSaved={vi.fn()} onGone={vi.fn()} onClose={vi.fn()}
      />
    );
    render(<ToastProvider><Signed><RouterProvider router={createMemoryRouter([{ path: "*", element }])} /></Signed></ToastProvider>);
    const rename = (name: string) => {
      press("Name and refresh");
      fireEvent.input(screen.getByLabelText("Name"), { target: { value: name } });
      press("Apply");
    };
    rename("Sales");
    expect(asks()).toBe(false);
    rename("Revenue");
    expect(asks()).toBe(true);
    rename("Sales");
    expect(asks()).toBe(false);
  });
});
