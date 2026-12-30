import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { use, useEffect } from "react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ApiError } from "../api/errors";
import type { Card, Dashboard, DashboardInput } from "../api/types";
import { MapMemoryContext, type MapView } from "../charts/mapMemory";
import { plainColumn } from "../questions/tableColumns";
import { routes as pages } from "../routes";
import { clearDrafts, draftNames } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { sendUntil } from "../test/events";
import { type Handler, serve } from "../test/server";
import { arrangeCards, toEdited } from "./cards";
import { screenState } from "./screenState";
import { keepingTab } from "./tabs";

const place = { x: 0, y: 0, width: 6, height: 4 };
const asking = (id: string, title: string, tab: string): Card => ({
  ...place,
  id,
  kind: "question",
  status: "ready",
  title,
  tab_id: tab,
  question: testQuestion(),
});
const note = (id: string, body: string, tab: string, more: Partial<Card> = {}): Card => ({
  ...place,
  id,
  kind: "text",
  status: "ready",
  title: "",
  body,
  format: "markdown",
  tab_id: tab,
  ...more,
});
const rows = () => ndjson([sourceLine(3), columnsLine(["n", "text"]), ["1"], lastLine]);
const runOf = (card: string) => `POST /api/dashboards/d1/cards/${card}/run`;
const settled = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve));
  });

const sales: Dashboard = {
  id: "d1",
  name: "Sales",
  description: "",
  refresh_seconds: null,
  version: 1,
  created_by: { id: "u1", name: "Ada" },
  folder_id: "00000000-0000-4000-8000-000000000001",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
  filters: [],
  tabs: [
    { id: "t1", name: "Orders" },
    { id: "t2", name: "Costs" },
  ],
  cards: [
    asking("a", "By month", "t1"),
    asking("b", "By team", "t2"),
    note("n", "# Read this\n[Other](/dashboards/d2)", "t2", { y: 4 }),
  ],
};

function start(path: string, more: Record<string, Handler> = {}, dashboard = sales) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/folders": () =>
      Response.json({ folders: [{ id: "00000000-0000-4000-8000-000000000001", name: "Team", parent_id: null }] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [dashboard] }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    [runOf("a")]: rows,
    [runOf("b")]: rows,
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  return { router, ...render(<RouterProvider router={router} />), ...server };
}

const press = (name: string | RegExp, role = "button") => {
  fireEvent.click(screen.getByRole(role, { name }));
};
const tab = (name: string) => screen.findByRole("tab", { name });

beforeEach(() => {
  clearDrafts();
});

describe("tabs of a dashboard", () => {
  it("run only the cards of the open one, and each of them once", async () => {
    const { sent, router } = start("/dashboards/d1");
    expect(await screen.findByRole("grid")).toBeDefined();
    expect([sent(runOf("a")).length, sent(runOf("b")).length]).toEqual([1, 0]);
    expect(screen.queryByRole("region", { name: "By team" })).toBeNull();

    fireEvent.keyDown(await tab("Orders"), { key: "ArrowRight" });
    expect(await screen.findByRole("region", { name: "By team" })).toBeDefined();
    expect(router.state.location.search).toBe("?tab-id=t2");
    expect(screen.getByRole("heading", { name: "Read this", level: 2 })).toBeDefined();
    expect(screen.getByRole("link", { name: "Other" }).getAttribute("href")).toBe("/dashboards/d2");
    await waitFor(() => {
      expect(sent(runOf("b"))).toHaveLength(1);
    });
    await screen.findByRole("grid");
    fireEvent.click(await tab("Orders"));
    expect(await screen.findByRole("grid")).toBeDefined();
    await settled();
    expect([sent(runOf("a")).length, sent(runOf("b")).length]).toEqual([1, 1]);

    // Everything can be another now, so the other tab asks again once it opens.
    press("Refresh");
    await waitFor(() => {
      expect(sent(runOf("a"))).toHaveLength(2);
    });
    await settled();
    expect(sent(runOf("b"))).toHaveLength(1);
    fireEvent.click(await tab("Costs"));
    await waitFor(() => {
      expect(sent(runOf("b"))).toHaveLength(2);
    });
  });

  it("stop what still runs when another one opens", async () => {
    const { sent } = start("/dashboards/d1", { [runOf("a")]: () => new Promise(() => undefined) });
    await screen.findByRole("button", { name: "Cancel" });
    fireEvent.click(await tab("Costs"));
    expect(await screen.findByRole("grid")).toBeDefined();
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });
    fireEvent.click(await tab("Orders"));
    await waitFor(() => {
      expect(sent(runOf("a"))).toHaveLength(2);
    });
  });

  it("open from the address, or the first one if that is gone", async () => {
    const first = start("/dashboards/d1?tab-id=t2");
    expect((await tab("Costs")).getAttribute("aria-selected")).toBe("true");
    first.unmount();
    start("/dashboards/d1?tab-id=gone");
    expect((await tab("Orders")).getAttribute("aria-selected")).toBe("true");
  });
});

describe("a link in a cell", () => {
  const number = () => ndjson([sourceLine(3), columnsLine(["n", "integer"]), ["1"], lastLine]);
  const leadingTo = (dashboard: string, url = ""): Dashboard => {
    const link =
      url === ""
        ? {
            kind: "dashboard" as const,
            url,
            dashboard_id: dashboard,
            dashboard_name: "Sales",
            filters: [{ filter_id: "f1", column: "n", name: "size", type: "text" as const }],
          }
        : { kind: "url" as const, url, dashboard_id: null, dashboard_name: null, filters: [] };
    const question = testQuestion();
    const linked = {
      ...question,
      visualization: { ...question.visualization, columns: [{ ...plainColumn("n"), link }] },
    };
    return {
      ...sales,
      filters: [{ id: "f1", name: "size", label: "", type: "text", default_value: null, locked: false }],
      cards: sales.cards.map((card) => (card.id === "b" ? { ...card, question: linked } : card)),
    };
  };
  const follow = async () => {
    const link = await screen.findByRole("link", { name: "1" });
    const href = link.getAttribute("href");
    fireEvent.click(link);
    return href;
  };

  it("keeps the open tab of the same dashboard", async () => {
    const { router } = start("/dashboards/d1?tab-id=t2", { [runOf("b")]: number }, leadingTo("d1"));
    expect(await follow()).toBe("/dashboards/d1?size=1&tab-id=t2");
    await waitFor(() => {
      expect(router.state.location.search).toBe("?size=1&tab-id=t2");
    });
    expect((await tab("Costs")).getAttribute("aria-selected")).toBe("true");
  });

  it("opens the tab that it names", async () => {
    const { router } = start(
      "/dashboards/d1?tab-id=t2",
      { [runOf("b")]: number },
      leadingTo("", "/dashboards/d1?size={{n}}&tab-id=t1"),
    );
    await follow();
    await waitFor(() => {
      expect(router.state.location.search).toBe("?size=1&tab-id=t1");
    });
    expect((await tab("Orders")).getAttribute("aria-selected")).toBe("true");
  });

  it("knows nothing of the tabs of another dashboard", () => {
    expect(keepingTab("/dashboards/d2?a=1", "/dashboards/d1", "t2")).toBe("/dashboards/d2?a=1");
    expect(keepingTab("/dashboards/d1", "/dashboards/d1", null)).toBe("/dashboards/d1");
    expect(keepingTab("/dashboards/D1#x", "/dashboards/d1/screen", "t2")).toBe("/dashboards/D1?tab-id=t2#x");
    expect(keepingTab("/questions/d1", "/dashboards/d1", "t2")).toBe("/questions/d1");
  });
});

describe("editing tabs", () => {
  const save = async (sent: ReturnType<typeof serve>["sent"]) => {
    press("Save");
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1")).toHaveLength(1);
    });
    return sent("PUT /api/dashboards/d1")[0] as DashboardInput;
  };
  const tabsOf = ({ cards }: DashboardInput) =>
    cards.map((card) => `${"id" in card ? card.id : "new"}: ${card.tab ?? ""} ${String(card.y)}`);
  const menu = async (button: string, item: string) => {
    fireEvent.click(await screen.findByRole("button", { name: button }));
    fireEvent.click(await screen.findByRole("menuitem", { name: item }));
  };

  it("adds the first ones, and puts the cards onto one of them", async () => {
    const plain: Dashboard = {
      ...sales,
      tabs: [],
      cards: sales.cards.slice(0, 1).map((card) => ({ ...card, tab_id: null })),
    };
    const { sent } = start("/dashboards/d1/edit", { "PUT /api/dashboards/d1": () => Response.json(sales) }, plain);
    fireEvent.click(await screen.findByRole("button", { name: "Add tab" }));
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.change(dialog.getByLabelText("Name of the new tab"), { target: { value: "Overview" } });
    fireEvent.click(dialog.getByRole("button", { name: "Add tab" }));
    expect(await dialog.findByText("Another tab has this name.")).toBeDefined();
    fireEvent.change(dialog.getByLabelText("Name of the new tab"), { target: { value: "Details" } });
    fireEvent.click(dialog.getByRole("button", { name: "Add tab" }));
    expect((await tab("Details")).getAttribute("aria-selected")).toBe("true");
    expect(screen.getByText("No cards yet")).toBeDefined();
    const input = await save(sent);
    expect(input.tabs).toEqual([{ name: "Overview" }, { name: "Details" }]);
    expect(tabsOf(input)).toEqual(["a: Overview 0"]);
  });

  it("renames, orders and removes them, and moves cards", async () => {
    const { sent } = start("/dashboards/d1/edit?tab-id=t2", { "PUT /api/dashboards/d1": () => Response.json(sales) });
    await menu("More for By team", "Orders");
    expect(await screen.findByText("By team is on the tab Orders now.")).toBeDefined();
    await menu("More for the tab Costs", "Move to the left");
    await menu("More for the tab Costs", "Rename");
    fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "Notes" } });
    press("Rename");
    await tab("Notes");
    const input = await save(sent);
    expect(input.tabs).toEqual([
      { id: "t2", name: "Notes" },
      { id: "t1", name: "Orders" },
    ]);
    expect(tabsOf(input)).toEqual(["a: Orders 0", "b: Orders 4", "n: Notes 0"]);
  });

  it("asks what happens to the cards of one that is removed", async () => {
    const { sent } = start("/dashboards/d1/edit?tab-id=t2", { "PUT /api/dashboards/d1": () => Response.json(sales) });
    await menu("More for the tab Costs", "Remove");
    press("Move them to Orders");
    const input = await save(sent);
    expect(input.tabs).toEqual([{ id: "t1", name: "Orders" }]);
    expect(tabsOf(input)).toEqual(["a: Orders 0", "b: Orders 4", "n: Orders 8"]);
  });

  it("keeps them in the draft", async () => {
    const first = start("/dashboards/d1/edit");
    fireEvent.click(await screen.findByRole("button", { name: "Add a tab" }));
    fireEvent.change(await screen.findByLabelText("Name"), { target: { value: "More" } });
    press("Add tab");
    await tab("More");
    await waitFor(() => {
      expect(draftNames("u1")).toHaveLength(1);
    });
    first.unmount();
    const { sent } = start("/dashboards/d1/edit", { "PUT /api/dashboards/d1": () => Response.json(sales) });
    expect(await tab("More")).toBeDefined();
    expect((await save(sent)).tabs).toEqual([
      { id: "t1", name: "Orders" },
      { id: "t2", name: "Costs" },
      { name: "More" },
    ]);
  });

  it("lets cards cover each other only on the same tab", () => {
    const cards = sales.cards.map(toEdited);
    expect(arrangeCards(cards)).toBe(cards);
  });
});

describe("the full screen", () => {
  it("has no menus, and ends with Escape", async () => {
    const { router } = start("/dashboards/d1?tab-id=t2");
    await screen.findByRole("grid");
    press("More for this dashboard");
    press("Full screen", "menuitem");
    const leave = await screen.findByRole("button", { name: "Leave the full screen" });
    expect(router.state.location.pathname + router.state.location.search).toBe("/dashboards/d1/screen?tab-id=t2");
    for (const name of ["Edit", "Share", "Refresh", "More for this dashboard"]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
    }
    expect(leave).toBeDefined();
    fireEvent.keyDown(document.body, { key: "Escape" });
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/dashboards/d1");
    });
    expect(await screen.findByRole("button", { name: "Refresh" })).toBeDefined();
  });

  it("shows a map as somebody moved it, also after it", async () => {
    const seen: (MapView | undefined)[] = [];
    // It draws on a canvas, which jsdom does not have.
    vi.doMock("../charts/MapCanvas", () => ({
      default: function Drawn() {
        const memory = use(MapMemoryContext);
        useEffect(() => {
          seen.push(memory?.read());
          return () => {
            memory?.keep({ center: [52, 4], zoom: 9.25 });
          };
        }, [memory]);
        return <p>The map</p>;
      },
    }));
    const question = testQuestion();
    const map = {
      ...question,
      visualization: {
        ...question.visualization,
        type: "map" as const,
        latitude_column: "north",
        longitude_column: "east",
      },
    };
    const places = () =>
      ndjson([sourceLine(3), columnsLine(["north", "integer"], ["east", "integer"]), ["52", "4"], lastLine]);
    start(
      "/dashboards/d1",
      { [runOf("a")]: places },
      { ...sales, cards: sales.cards.map((card) => (card.id === "a" ? { ...card, question: map } : card)) },
    );
    await screen.findByText("The map");
    fireEvent.keyDown(document.body, { key: "f" });
    fireEvent.click(await screen.findByRole("button", { name: "Leave the full screen" }));
    await screen.findByRole("button", { name: "Refresh" });
    await waitFor(() => {
      expect(seen).toEqual([undefined, { center: [52, 4], zoom: 9.25 }, { center: [52, 4], zoom: 9.25 }]);
    });
    vi.doUnmock("../charts/MapCanvas");
  });

  it("keeps the numbers when the server is away, and says so", async () => {
    const { routes } = start("/dashboards/d1/screen", {}, { ...sales, refresh_seconds: 10 });
    await screen.findByRole("grid");
    expect(await screen.findByText(/^Updated .*, every 10 seconds$/)).toBeDefined();
    routes["GET /api/dashboards/d1"] = () => Promise.reject(new TypeError("Failed to fetch"));
    fireEvent.keyDown(document.body, { key: "r" });
    expect(
      await screen.findByText(/^The connection is lost. These numbers are from \d\d:\d\d:\d\d\.$/, {
        selector: '[role="alert"]',
      }),
    ).toBeDefined();
    expect(screen.getByRole("grid")).toBeDefined();
  });

  it("keeps the numbers of a card whose query fails, and says so", async () => {
    const { routes } = start("/dashboards/d1/screen");
    await screen.findByRole("grid");
    routes[runOf("a")] = () =>
      ndjson([sourceLine(3), { error: { code: "connection_failed", message: "The database is away." } }]);
    fireEvent.keyDown(document.body, { key: "r" });
    expect(await screen.findByText(/^A card could not be refreshed\. Its numbers are from/)).toBeDefined();
    expect(screen.getByRole("grid")).toBeDefined();
    const refuse = (status: number, code: string) => () =>
      Response.json({ error: { code, message: "No." } }, { status });
    routes[runOf("a")] = refuse(502, "connection_failed");
    fireEvent.keyDown(document.body, { key: "r" });
    await settled();
    expect(screen.getByRole("grid")).toBeDefined();
    // Whoever lost the access does not go on seeing the rows.
    routes[runOf("a")] = refuse(404, "not_found");
    fireEvent.keyDown(document.body, { key: "r" });
    await waitFor(() => {
      expect(screen.queryByRole("grid")).toBeNull();
    });
  });

  it("tries again by itself if the server was not there at first", async () => {
    const page = start("/dashboards/d1/screen", {
      "GET /api/dashboards/d1": () =>
        Response.json({ error: { code: "starting", message: "It starts." } }, { status: 503 }),
    });
    await screen.findByRole("button", { name: "Try again" });
    page.routes["GET /api/dashboards/d1"] = () => Response.json(sales);
    await sendUntil(
      () => new Event("online"),
      () => screen.getByRole("grid"),
    );
  });

  it("tries again by itself if nobody knew yet who is signed in", async () => {
    const away = () => Response.json({ error: { code: "starting", message: "It starts." } }, { status: 503 });
    const signedIn = () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" });
    const page = start("/dashboards/d1/screen", { "GET /api/account": away });
    await screen.findByText("Plotgres cannot be opened");
    await sendUntil(
      () => new Event("online"),
      () => {
        expect(page.sent("GET /api/account").length).toBeGreaterThan(1);
      },
    );
    await screen.findByText("Plotgres cannot be opened");
    page.routes["GET /api/account"] = signedIn;
    await sendUntil(
      () => new Event("online"),
      () => screen.getByRole("grid"),
    );
    page.unmount();
    // Where somebody sits, they decide.
    const other = start("/dashboards/d1", { "GET /api/account": away });
    await screen.findByText("Plotgres cannot be opened");
    fireEvent(window, new Event("online"));
    await settled();
    expect(other.sent("GET /api/account")).toHaveLength(1);
  });

  it("shows the error of a question that changed, and not that it waits", async () => {
    const { routes, sent } = start("/dashboards/d1/screen");
    await screen.findByRole("grid");
    const [first] = sales.cards;
    routes["GET /api/dashboards/d1"] = () =>
      Response.json({ ...sales, version: 2, cards: [{ ...first, question: testQuestion({ version: 4 }) }] });
    routes[runOf("a")] = () =>
      ndjson([sourceLine(4), { error: { code: "query_failed", message: "There is no such column." } }]);
    for (const runs of [2, 3]) {
      fireEvent.keyDown(document.body, { key: "r" });
      await waitFor(() => {
        expect(sent(runOf("a"))).toHaveLength(runs);
      });
      await settled();
      expect(screen.getByText("There is no such column.")).toBeDefined();
      expect(screen.queryByText("Waiting to run")).toBeNull();
      expect(screen.getByText("A card could not be refreshed.")).toBeDefined();
    }
  });

  it("keeps the screen awake while it is open", async () => {
    const release = vi.fn(() => Promise.resolve());
    const request = vi.fn(() => Promise.resolve({ released: false, release }));
    Object.defineProperty(navigator, "wakeLock", { value: { request }, configurable: true });
    const page = start("/dashboards/d1/screen");
    await waitFor(() => {
      expect(request).toHaveBeenCalledWith("screen");
    });
    await settled();
    page.unmount();
    expect(release).toHaveBeenCalledOnce();
    Reflect.deleteProperty(navigator, "wakeLock");
  });

  it("says how old the numbers are", () => {
    const now = new Date(2026, 0, 31, 12, 0, 0).getTime();
    const seen = { now, updatedAt: now - 60_000, seconds: 30, online: true, error: undefined, failed: [] };
    expect(screenState(seen)).toEqual({ isWarning: false, text: "Updated 11:59:00, every 30 seconds" });
    expect(screenState({ ...seen, seconds: null })).toEqual({
      isWarning: false,
      text: "Updated 11:59:00, does not refresh itself",
    });
    expect(screenState({ ...seen, seconds: 10 })).toEqual({
      isWarning: true,
      text: "These numbers are out of date. They are from 11:59:00.",
    });
    expect(screenState({ ...seen, online: false, updatedAt: now - 86_400_000 }).text).toBe(
      "The connection is lost. These numbers are from 12:00:00 on January 30.",
    );
    expect(screenState({ ...seen, error: new ApiError("internal", "It broke.") }).text).toBe(
      "The last refresh failed. It broke. These numbers are from 11:59:00.",
    );
    expect(screenState({ ...seen, failed: [{ from: now - 120_000 }, {}] })).toEqual({
      isWarning: true,
      text: "2 cards could not be refreshed. Their numbers are from 11:58:00.",
    });
    expect(screenState({ ...seen, updatedAt: undefined })).toEqual({ isWarning: false, text: "" });
  });
});

it("makes a copy, and says what is missing", async () => {
  const { sent, router } = start("/dashboards/d1", {
    "POST /api/dashboards/d1/copy": () =>
      Response.json(
        { id: "d2", name: "Mine", cards_left_out: 2, lists_left_out: 0, questions_shared: 1 },
        { status: 201 },
      ),
    "GET /api/dashboards/d2": () => Response.json({ ...sales, id: "d2", name: "Mine" }),
  });
  await screen.findByRole("grid");
  press("More for this dashboard");
  press("Make a copy", "menuitem");
  const name = await screen.findByLabelText<HTMLInputElement>("Name");
  expect(name.value).toBe("Sales (copy)");
  fireEvent.change(name, { target: { value: "Mine" } });
  fireEvent.click(screen.getByRole("checkbox", { name: /Copy its questions too/ }));
  press("Make a copy");
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/dashboards/d2");
  });
  expect(sent("POST /api/dashboards/d1/copy")).toEqual([{ name: "Mine", folder_id: "personal", with_questions: true }]);
  expect((await screen.findAllByText(/2 cards are missing.*One question is still the same/)).length).toBeGreaterThan(0);
});
