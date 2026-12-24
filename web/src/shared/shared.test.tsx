import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { tableVisualization } from "../questions/visualization";
import { columnsLine, ndjson } from "../test/api";
import { serve } from "../test/server";
import { readAddress, writeAddress } from "./address";
import type { SharedCard, SharedDashboard } from "./api";
import { receivers } from "./height";
import { SharedPage } from "./SharedPage";

const card: SharedCard = { key: "k1", kind: "question", title: "Orders", x: 0, y: 0, width: 6, height: 4, visualization: tableVisualization, filters: ["city"] };
const note: SharedCard = { key: "k2", kind: "text", title: "Note", body: "<b>Paid</b> orders", x: 6, y: 0, width: 6, height: 4, filters: [] };
const dashboard: SharedDashboard = {
  name: "Sales", description: "For partners", refresh_seconds: null, version: 4, embed_origins: [],
  filters: [{ name: "city", label: "City", type: "text", default_value: null, required: false }], cards: [card, note],
};
const run = "POST /api/public/cards/k1/run";
const rows = (value: string) => ndjson([{ state: "running" }, columnsLine(["n", "integer"]), [value], { row_count: 1, truncated: false }]);
const gone = () => Response.json({ error: { code: "link_not_found", message: "This link does not work." } }, { status: 404 });

function open(changes: Parameters<typeof serve>[0] = {}, { embedded = false, hash = "#the-token" } = {}) {
  window.history.replaceState(null, "", `/shared${hash}`);
  const server = serve({ "GET /api/public/dashboard": () => Response.json(dashboard), [run]: () => rows("7"), ...changes });
  return { ...server, ...render(<SharedPage embedded={embedded} />) };
}

beforeEach(() => { localStorage.clear(); });

it("shows the cards, and sends the token only in a header", async () => {
  const { sent } = open();
  expect(await screen.findByText("7")).toBeDefined();
  expect(screen.getByRole("heading", { level: 1, name: "Sales" })).toBeDefined();
  expect(screen.getByText("<b>Paid</b> orders")).toBeDefined();
  expect(document.title).toBe("Sales");
  expect(sent(run)).toEqual([{ version: 4, filters: {} }]);
  for (const [path, options] of vi.mocked(fetch).mock.calls) {
    expect(path).not.toContain("the-token");
    expect(options).toMatchObject({ credentials: "omit", referrerPolicy: "no-referrer" });
    expect(new Headers(options?.headers).get("Plotgres-Link")).toBe("the-token");
  }
  // There is nothing that leads into the app.
  expect(screen.queryAllByRole("link")).toEqual([]);
  expect(screen.queryByRole("navigation")).toBeNull();
});

it("keeps the filters in the part of the address that nobody gets", async () => {
  const { sent } = open({}, { hash: "#the-token?city=Oslo&unknown=x" });
  expect((await screen.findByLabelText<HTMLInputElement>(/^City/)).value).toBe("Oslo");
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome & more" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => { expect(sent(run)).toHaveLength(2); });
  expect(sent(run)).toEqual([{ version: 4, filters: { city: "Oslo" } }, { version: 4, filters: { city: "Rome & more" } }]);
  expect(window.location.search).toBe("");
  expect(readAddress(window.location.hash)).toEqual({ token: "the-token", values: { city: ["Rome & more"] } });
});

it("keeps one text that looks like a list as it is", async () => {
  const { sent } = open({}, { hash: `#the-token?city=${encodeURIComponent('["a","b"]')}` });
  expect((await screen.findByLabelText<HTMLInputElement>(/^City/)).value).toBe('["a","b"]');
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: '["c","d"]' } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => { expect(sent(run)).toHaveLength(2); });
  expect(sent(run)[1]).toEqual({ version: 4, filters: { city: '["c","d"]' } });
});

it("searches the lists of the filters with its token, and sends several values", async () => {
  const search = "POST /api/public/filters/city/choices";
  const filters = [{ name: "city", label: "City", type: "text" as const, default_value: null, multiple: true, required: false, choices: { from: "" as const, hidden: true } }];
  const { sent } = open({
    "GET /api/public/dashboard": () => Response.json({ ...dashboard, filters }),
    [search]: () => Response.json({ choices: [{ value: "Oslo", label: "Oslo" }, { value: "Rome", label: "Rome" }], selected: [], more: false }),
  }, { hash: "#the-token?city=Oslo" });
  fireEvent.click(await screen.findByRole("button", { name: "City: Oslo" }));
  fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
  fireEvent.click(screen.getByRole("button", { name: "Done" }));
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => { expect(sent(run)).toHaveLength(2); });
  expect(sent(run)[1]).toEqual({ version: 4, filters: { city: ["Oslo", "Rome"] } });
  expect(sent(search)[0]).toEqual({ search: "", selected: [], refresh: false, filters: {} });
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Oslo", "Rome"] });
});

it("says the same for every link that does not work, and shows nothing of it any more", async () => {
  const server = open();
  expect(await screen.findByText("7")).toBeDefined();
  server.routes["GET /api/public/dashboard"] = gone;
  server.routes[run] = gone;
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  expect(await screen.findByRole("heading", { name: "This link does not work" })).toBeDefined();
  expect(screen.queryByText("Sales")).toBeNull();
  expect(screen.queryByText("7")).toBeNull();
});

it("says that long gaps are not filled", async () => {
  open({ [run]: () => ndjson([columnsLine(["n", "integer"]), ["7"], { row_count: 1, truncated: false, has_gaps: true }]) });
  expect(await screen.findByText("Some periods without rows are missing")).toBeDefined();
});

it("loads the dashboard again if it changed", async () => {
  let version = 4;
  const server = open({
    "GET /api/public/dashboard": () => Response.json({ ...dashboard, version }),
    [run]: (body) => {
      version = 5;
      return (body as { version: number }).version === 5 ? rows("8")
        : Response.json({ error: { code: "dashboard_changed", message: "This was changed just now." } }, { status: 409 });
    },
  });
  expect(await screen.findByText("8")).toBeDefined();
  expect(server.sent(run)).toEqual([{ version: 4, filters: {} }, { version: 5, filters: {} }]);
});

it("shows what went wrong with one card, and the others", async () => {
  open({ [run]: () => ndjson([{ state: "running" }, { row_count: 0, truncated: false, error: { code: "card_failed", message: "This card cannot be shown now." } }]) });
  const failed = await screen.findByRole("region", { name: "Orders" });
  expect(await within(failed).findByText("This card cannot be shown now.")).toBeDefined();
  expect(screen.getByText("<b>Paid</b> orders")).toBeDefined();
});

it("comes again by itself when too many people look", async () => {
  vi.spyOn(Math, "random").mockReturnValue(0);
  let attempts = 0;
  open({ [run]: () => (++attempts === 1 ? Response.json({ error: { code: "busy", message: "Many people." } }, { status: 429 }) : rows("9")) });
  expect(await screen.findByText("9")).toBeDefined();
  expect(attempts).toBe(2);
});

it("names one card by its title", async () => {
  open({ "GET /api/public/dashboard": () => Response.json({ ...dashboard, name: "", description: "", cards: [card] }) }, { embedded: true });
  expect(await screen.findByText("7")).toBeDefined();
  expect(document.title).toBe("Orders");
});

it("tells its height only to sites that are listed", () => {
  const allowed = ["https://a.example", "https://b.example"];
  expect(receivers(allowed, ["https://b.example", "https://a.example"])).toEqual(["https://b.example"]);
  expect(receivers(allowed, ["https://evil.example"])).toEqual([]);
  // A browser that does not say it delivers to nobody else either.
  expect(receivers(allowed, undefined)).toEqual(allowed);

  const parent = { postMessage: vi.fn() };
  vi.spyOn(window, "parent", "get").mockReturnValue(parent as unknown as Window);
  open({ "GET /api/public/dashboard": () => Response.json({ ...dashboard, embed_origins: allowed }) });
  expect(parent.postMessage).not.toHaveBeenCalled();
});

it("runs only the open tab, and keeps it in the address", async () => {
  const other = "POST /api/public/cards/k3/run";
  const { sent } = open({
    "GET /api/public/dashboard": () => Response.json({
      ...dashboard, tabs: [{ key: "x", name: "Orders" }, { key: "y", name: "More" }],
      cards: [{ ...card, tab: "x" }, { ...card, key: "k3", title: "Costs", tab: "y" }, { ...note, tab: "y", format: "markdown", body: "**Paid** [orders](/dashboards/1)" }],
    } satisfies SharedDashboard),
    [other]: () => rows("8"),
  }, { hash: "#the-token?city=Oslo" });
  expect(await screen.findByText("7")).toBeDefined();
  expect(sent(other)).toEqual([]);
  fireEvent.click(screen.getByRole("tab", { name: "More" }));
  expect(await screen.findByText("8")).toBeDefined();
  expect(screen.getByRole("link", { name: "orders" }).getAttribute("target")).toBe("_blank");
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Oslo"], "tab-id": ["y"] });
  // The filters are for all tabs, and leave the open one alone.
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => { expect(sent(other)).toHaveLength(2); });
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Rome"], "tab-id": ["y"] });
  expect(sent(run)).toHaveLength(1);
  fireEvent.click(screen.getByRole("tab", { name: "Orders" }));
  await waitFor(() => { expect(sent(run)).toEqual([{ version: 4, filters: { city: "Oslo" } }, { version: 4, filters: { city: "Rome" } }]); });
});

it("writes and reads addresses", () => {
  for (const address of [{ token: "t", values: {} }, { token: "t", values: { a: ["1"], b: ["x?y#z&=%"], c: ['["a","b"]'], d: ["a", "b"] } }]) {
    expect(readAddress(writeAddress(address))).toEqual(address);
  }
  expect(readAddress("")).toEqual({ token: "", values: {} });
});
