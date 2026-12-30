import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { createMemoryRouter, MemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { Card, Dashboard } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, stateLine, testQuestion, testSession } from "../test/api";
import { rememberShown } from "../charts/shown";
import { viewOf } from "../results/looks";
import { resultFromColumns } from "../results/resultSet";
import { ToastProvider } from "../ui";
import { rebase, toDashboardInput, toEdited } from "./cards";
import { DashboardEditor } from "./DashboardEditor";
import { CardResult } from "./CardResult";
import { Figures } from "./Figures";
import { toDashboardDraft } from "./draft";
import { DashboardView } from "./DashboardView";
import { useAutoRefresh } from "./useAutoRefresh";
import { askedBy, parallelCards, parallelInAll, parallelMultiplexed, useCardRuns } from "./useCardRuns";

const session = testSession();
const Signed = ({ children }: { children: ReactNode }) => <SessionContext value={session}>{children}</SessionContext>;

afterEach(() => {
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const place = { x: 0, y: 0, width: 6, height: 4 };
const about = askedBy(testQuestion());
const ready: Card = { ...place, id: "a", kind: "question", status: "ready", title: "", question: testQuestion() };
const text: Card = {
  ...place,
  id: "t",
  y: 4,
  kind: "text",
  status: "ready",
  title: "",
  body: "Only <b>paid</b> orders",
};
const hidden: Card = { ...place, id: "h", x: 6, kind: "question", status: "no_access" };
const deleted: Card = { ...place, id: "d", x: 6, y: 4, kind: "question", status: "question_deleted" };

const noFilters: Dashboard["filters"] = [];
const noValues = {};

describe("running cards", () => {
  it("runs only a few at once, and one that fails does not stop the others", async () => {
    const waiting: ((response: Response) => void)[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Promise<Response>((resolve) => {
            waiting.push(resolve);
          }),
      ),
    );
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const jobs = Array.from({ length: 7 }, (_, index) => ({
      key: String(index),
      path: `/${String(index)}`,
      body: {},
      question: testQuestion(),
    }));
    act(() => {
      result.current.start(jobs);
    });
    expect(waiting).toHaveLength(parallelCards);
    expect(result.current.running).toBe(true);

    for (let index = 0; index < jobs.length; index++) {
      await waitFor(() => {
        expect(waiting.length).toBeGreaterThan(index);
      });
      await act(async () => {
        waiting[index]?.(
          index === 2
            ? new Response("Bad gateway", { status: 502 })
            : ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
        );
        await Promise.resolve();
      });
    }
    await waitFor(() => {
      expect(result.current.running).toBe(false);
    });
    expect([...result.current.runs.values()].map(({ execution }) => execution.state)).toEqual(
      jobs.map((_, index) => (index === 2 ? "failed" : "succeeded")),
    );
  });

  const on = (connection: string, count: number) =>
    Array.from({ length: count }, (_, index) => ({
      key: `${connection}${String(index)}`,
      path: `/${connection}${String(index)}`,
      body: {},
      question: testQuestion({ connection: { id: connection, name: connection } }),
    }));
  const neverAnswers = () =>
    vi.fn(
      (_path: string, { signal }: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          signal?.addEventListener("abort", () => {
            reject(new DOMException("Aborted", "AbortError"));
          });
        }),
    );

  it("gives each connection its share", () => {
    const fetch = neverAnswers();
    vi.stubGlobal("fetch", fetch);
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    act(() => {
      result.current.start([...on("a", 6), ...on("b", 2), ...on("c", 1)]);
    });
    expect(fetch.mock.calls.map(([path]) => path)).toEqual(["/a0", "/b0", "/c0", "/a1", "/b1"]);
    expect(fetch).toHaveBeenCalledTimes(parallelInAll);
    expect(result.current.runs.get("b1")?.execution).toMatchObject({ state: "running", waiting: undefined });
    expect(result.current.runs.get("a2")?.execution).toMatchObject({ state: "running", waiting: "own" });
  });

  it("runs more at once where requests share a connection", () => {
    const fetch = neverAnswers();
    vi.stubGlobal("fetch", fetch);
    vi.spyOn(performance, "getEntriesByType").mockReturnValue([
      { nextHopProtocol: "h2" } as PerformanceNavigationTiming,
    ]);
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    act(() => {
      result.current.start([...on("a", 6), ...on("b", 6)]);
    });
    expect(fetch).toHaveBeenCalledTimes(parallelMultiplexed);
    vi.restoreAllMocks();
  });

  it("says what a card waits for", async () => {
    let send: (line: unknown) => void = () => undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          new Response(
            new ReadableStream<Uint8Array>({
              start(controller) {
                send = (line) => {
                  controller.enqueue(new TextEncoder().encode(`${JSON.stringify(line)}\n`));
                };
              },
            }),
          ),
        ),
      ),
    );
    function Cards() {
      const { runs, start } = useCardRuns();
      return (
        <>
          <button
            onClick={() => {
              start([{ key: "a", path: "/a", body: {}, question: testQuestion() }]);
            }}
          >
            Start
          </button>
          <DashboardView folderId="f" filters={[]} values={{}} cards={[ready]} runs={runs} />
        </>
      );
    }
    render(
      <MemoryRouter>
        <Signed>
          <Cards />
        </Signed>
      </MemoryRouter>,
    );
    fireEvent.click(screen.getByRole("button", { name: "Start" }));
    expect(screen.getByText("Running the query")).toBeDefined();
    send(stateLine("waiting_for_own"));
    // Everyone can read why it takes long. That it runs is only said to screen readers.
    expect((await screen.findByText("Waiting for your other queries")).classList.contains("visually-hidden")).toBe(
      false,
    );
    send(stateLine("waiting_for_others"));
    expect(await screen.findByText("Waiting for a free place")).toBeDefined();
    send(stateLine("running"));
    expect(await screen.findByText("Running the query")).toBeDefined();
  });

  it("stops all of them, and keeps the answers that there were", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]))),
    );
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const jobs = on("a", 5);
    act(() => {
      result.current.start(jobs.slice(0, 1));
    });
    await waitFor(() => {
      expect(result.current.running).toBe(false);
    });

    const fetch = neverAnswers();
    vi.stubGlobal("fetch", fetch);
    act(() => {
      result.current.start(jobs);
    });
    act(() => {
      result.current.cancel();
    });
    expect(result.current.running).toBe(false);
    // Nothing that was in the queue starts now.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve));
    });
    expect(fetch).toHaveBeenCalledTimes(parallelCards);
    expect(fetch.mock.calls.every(([, { signal }]) => signal?.aborted)).toBe(true);
    expect([...result.current.runs.values()].map(({ execution }) => execution.state)).toEqual([
      "succeeded",
      ...Array<string>(4).fill("cancelled"),
    ]);

    act(() => {
      result.current.start(jobs);
    });
    expect(result.current.runs.get("a1")).toMatchObject({ refreshing: true, execution: { state: "running" } });
    await waitFor(() => {
      expect(fetch).toHaveBeenCalledTimes(2 * parallelCards);
    });
  });

  it("keeps the last answer while it refreshes", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() => Promise.resolve(ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]))),
    );
    const { result } = renderHook(() => useCardRuns(), { wrapper: Signed });
    const job = { key: "a", path: "/a", body: {}, question: testQuestion() };
    act(() => {
      result.current.start([job]);
    });
    expect(result.current.runs.get("a")).toMatchObject({ refreshing: true, execution: { state: "running" } });
    await waitFor(() => {
      expect(result.current.running).toBe(false);
    });
    act(() => {
      result.current.start([job]);
    });
    expect(result.current.runs.get("a")).toMatchObject({ refreshing: true, execution: { state: "succeeded" } });
    await waitFor(() => {
      expect(result.current.running).toBe(false);
    });
  });
});

it("draws only the card again that got an answer", () => {
  const shown = vi.fn(rememberShown());
  const cards = [ready, { ...ready, id: "b", y: 4 }];
  const answered = {
    execution: { state: "failed", error: { message: "No such table" } },
    about,
    question: testQuestion(),
    refreshing: false,
  } as const;
  const view = (runs: Parameters<typeof DashboardView>[0]["runs"]) => (
    <MemoryRouter>
      <Signed>
        <DashboardView folderId="f1" cards={cards} runs={runs} filters={noFilters} values={noValues} shown={shown} />
      </Signed>
    </MemoryRouter>
  );
  const { rerender } = render(view(new Map()));
  shown.mockClear();
  rerender(view(new Map([["b", answered]])));
  expect(shown.mock.calls).toEqual([["b"]]);
});

it("refreshes again after each refresh, but not while it runs or nobody looks", () => {
  vi.useFakeTimers();
  const refresh = vi.fn();
  const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  const { rerender } = renderHook(
    ({ busy }) => {
      useAutoRefresh({ seconds: 10, busy, refresh });
    },
    { wrapper: Signed, initialProps: { busy: true } },
  );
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
  const runs = new Map([
    [
      "a",
      {
        about,
        question: testQuestion(),
        refreshing: false,
        execution: { state: "failed" as const, error: { message: "division by zero" } },
      },
    ],
  ]);
  render(
    <MemoryRouter>
      <DashboardView
        folderId="f"
        filters={[]}
        values={{}}
        cards={[deleted, text, hidden, ready]}
        runs={runs}
        ask={["Ada", "Bo"]}
      />
    </MemoryRouter>,
  );
  // In reading order, whatever the order of the answer.
  expect(screen.getAllByRole("region").map((card) => card.getAttribute("aria-label"))).toEqual([
    "Orders",
    "No access",
    "Text",
    "Question deleted",
  ]);
  expect(screen.getByText("division by zero")).toBeDefined();
  expect(
    screen.getByText("You do not have access to the data of this card. Ada or Bo can give it to you."),
  ).toBeDefined();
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
        { ...place, y: 4, id: "t", title: "", body: "Only <b>paid</b> orders", format: "plain" },
        { ...place, x: 6, id: "h" },
      ],
    });
  });

  it("keeps nothing of how a question is made in the browser", () => {
    const definition = {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ aggregate: "count" as const }],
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
      { ...place, y: 4, id: "t", title: "", body: "Only <b>paid</b> orders", format: "plain" },
    ]);
  });
});

describe("editing a dashboard", () => {
  const dashboard: Dashboard = {
    id: "d1",
    name: "Sales",
    description: "",
    refresh_seconds: null,
    version: 1,
    created_by: { id: "u1", name: "Ada" },
    folder_id: "00000000-0000-4000-8000-000000000001",
    owner: { id: "u1", name: "Ada" },
    tags: [],
    updated_at: "",
    filters: [],
    cards: [text],
  };
  /** Browsers ask before the page is left if the event is prevented. */
  const asks = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }));
  const press = (name: string) => {
    fireEvent.click(screen.getByRole("button", { name }));
  };

  it("asks before it is left only if something would be lost", () => {
    const element = (
      <DashboardEditor
        dashboard={dashboard}
        newest={dashboard}
        runs={new Map()}
        onRun={vi.fn()}
        onStop={vi.fn()}
        onSaved={vi.fn()}
        onGone={vi.fn()}
        onClose={vi.fn()}
      />
    );
    render(
      <ToastProvider>
        <Signed>
          <RouterProvider router={createMemoryRouter([{ path: "*", element }])} />
        </Signed>
      </ToastProvider>,
    );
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

it("says the new size of a card that was resized with the keys", async () => {
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(1200);
  const dashboard: Dashboard = {
    id: "d1",
    name: "Sales",
    description: "",
    refresh_seconds: null,
    version: 1,
    created_by: { id: "u1", name: "Ada" },
    folder_id: "00000000-0000-4000-8000-000000000001",
    owner: { id: "u1", name: "Ada" },
    tags: [],
    updated_at: "",
    filters: [],
    cards: [text],
  };
  const element = (
    <DashboardEditor
      dashboard={dashboard}
      newest={dashboard}
      runs={new Map()}
      onRun={vi.fn()}
      onStop={vi.fn()}
      onSaved={vi.fn()}
      onGone={vi.fn()}
      onClose={vi.fn()}
    />
  );
  render(
    <ToastProvider>
      <Signed>
        <RouterProvider router={createMemoryRouter([{ path: "*", element }])} />
      </Signed>
    </ToastProvider>,
  );
  fireEvent.keyDown(await screen.findByRole("slider"), { key: "ArrowRight" });
  await waitFor(() => {
    expect(screen.getAllByRole("status").map(({ textContent }) => textContent)).toContainEqual(
      expect.stringMatching(/ is 7 columns wide and 4 rows high\.$/),
    );
  });
  vi.restoreAllMocks();
});

describe("key figures", () => {
  const show = (cut: boolean) => {
    vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(cut ? 200 : 80);
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(80);
    render(
      <Figures result={viewOf(resultFromColumns([{ name: "average_order_without_tax", type: "integer" }], [["5"]]))} />,
    );
  };

  it("say if the database chose their row, and not if the author did", () => {
    const one = { ...resultFromColumns([{ name: "amount", type: "integer" }], [["5"]]), limited: true };
    const { rerender } = render(<CardResult result={{ ...one, unsorted: true }} spec={undefined} title="Amount" />);
    expect(screen.getByText("5")).toBeDefined();
    expect(screen.getByText("The database chose this row. A limit can have left out others")).toBeDefined();
    rerender(<CardResult result={{ ...one, limited: false, truncated: true }} spec={undefined} title="Amount" />);
    expect(screen.getByText("5")).toBeDefined();
    expect(screen.getByText("Cut at the limit, more rows exist")).toBeDefined();
    rerender(<CardResult result={one} spec={undefined} title="Amount" />);
    expect(screen.getByText("5")).toBeDefined();
    expect(screen.queryByText(/A limit can have left out/)).toBeNull();
  });

  it("show a name that is cut as a whole when it is pressed", () => {
    show(true);
    const name = screen.getByRole("button", { name: "average_order_without_tax" });
    expect(name.getAttribute("aria-expanded")).toBe("false");
    fireEvent.click(name);
    expect(name.getAttribute("aria-expanded")).toBe("true");
    expect(name.querySelector("[data-whole]")?.textContent).toBe("average_order_without_tax");
  });

  it("have no button for a name that fits", () => {
    show(false);
    expect(screen.getByText("average_order_without_tax")).toBeDefined();
    expect(screen.queryByRole("button")).toBeNull();
  });
});
