import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { use, useEffect, useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MapBackgroundContext, type Tiles } from "../charts/mapBackground";
import { tableVisualization } from "../questions/visualization";
import { columnsLine, ndjson } from "../test/api";
import { placeCards } from "../test/places";
import { serve } from "../test/server";
import { readAddress, writeAddress } from "./address";
import type { SharedCard, SharedDashboard } from "./api";
import { receivers } from "./height";
import { SharedPage } from "./SharedPage";

const card: SharedCard = {
  key: "k1",
  kind: "question",
  title: "Orders",
  x: 0,
  y: 0,
  width: 6,
  height: 4,
  visualization: tableVisualization,
  filters: ["city"],
};
const note: SharedCard = {
  key: "k2",
  kind: "text",
  title: "Note",
  body: "<b>Paid</b> orders",
  x: 6,
  y: 0,
  width: 6,
  height: 4,
  filters: [],
};
const dashboard: SharedDashboard = {
  name: "Sales",
  description: "For partners",
  refresh_seconds: null,
  version: 4,
  embed_origins: [],
  filters: [{ name: "city", label: "City", type: "text", default_value: null, required: false }],
  cards: [card, note],
};
const run = "POST /api/public/cards/k1/run";
const rows = (value: string) =>
  ndjson([{ state: "running" }, columnsLine(["n", "integer"]), [value], { row_count: 1, truncated: false }]);
const gone = () =>
  Response.json({ error: { code: "link_not_found", message: "This link does not work." } }, { status: 404 });

function open(changes: Parameters<typeof serve>[0] = {}, { embedded = false, hash = "#the-token" } = {}) {
  window.history.replaceState(null, "", `/shared${hash}`);
  const server = serve({
    "GET /api/public/dashboard": () => Response.json(dashboard),
    [run]: () => rows("7"),
    ...changes,
  });
  return { ...server, ...render(<SharedPage embedded={embedded} />) };
}

beforeEach(() => {
  localStorage.clear();
});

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

/** Nothing draws on a canvas here. A map is the makers of its pictures. */
const showMakers = () => {
  vi.doMock("../charts/MapCanvas", () => ({
    default: function Makers() {
      const load = use(MapBackgroundContext);
      const [tiles, setTiles] = useState<Tiles | null>(null);
      useEffect(() => {
        void load().then(setTiles);
      }, [load]);
      return <p>{tiles?.makers.map(({ text }) => text)}</p>;
    },
  }));
};

it("asks for the pictures below a map with the link", async () => {
  showMakers();
  const visualization = { ...tableVisualization, type: "map" as const, x_column: "place" };
  const { sent } = open({
    "GET /api/public/dashboard": () => Response.json({ ...dashboard, cards: [{ ...card, visualization }] }),
    [run]: () =>
      ndjson([
        columnsLine(["place", "geometry"]),
        ['{"type":"Point","coordinates":[1,2]}'],
        { row_count: 1, truncated: false },
      ]),
    "GET /api/public/map": () => Response.json({ tiles_url: "/tiles/{z}/{x}/{y}.png", attribution: "© Example" }),
  });
  expect(await screen.findByText(/© Example/)).toBeDefined();
  expect(sent("GET /api/public/map")).toHaveLength(1);
  for (const [, options] of vi.mocked(fetch).mock.calls) {
    expect(new Headers(options?.headers).get("Plotgres-Link")).toBe("the-token");
  }
});

it("keeps the filters in the part of the address that nobody gets", async () => {
  const { sent } = open({}, { hash: "#the-token?city=Oslo&unknown=x" });
  expect((await screen.findByLabelText<HTMLInputElement>(/^City/)).value).toBe("Oslo");
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome & more" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => {
    expect(sent(run)).toHaveLength(2);
  });
  expect(sent(run)).toEqual([
    { version: 4, filters: { city: "Oslo" } },
    { version: 4, filters: { city: "Rome & more" } },
  ]);
  expect(window.location.search).toBe("");
  expect(readAddress(window.location.hash)).toEqual({ token: "the-token", values: { city: ["Rome & more"] } });
});

it("filters the page with a click, only with filters that can be changed here", async () => {
  // Without a layout, a table has no cells.
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(900);
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(600);
  for (const [size, value] of [
    ["clientWidth", 900],
    ["clientHeight", 600],
    ["scrollWidth", 9000],
    ["scrollHeight", 9000],
  ] as const) {
    vi.spyOn(Element.prototype, size, "get").mockReturnValue(value);
  }
  const clicked = (filter: string) => ({
    "GET /api/public/dashboard": () =>
      Response.json({ ...dashboard, cards: [{ ...card, click: { values: [{ column: "n", filter }] } }] }),
  });
  const { sent, unmount } = open({
    ...clicked("city"),
    [run]: () => ndjson([columnsLine(["n", "text"]), ["Oslo"], ["Rome"], { row_count: 2, truncated: false }]),
  });
  const press = (name: string) => {
    fireEvent.mouseDown(screen.getByRole("gridcell", { name }));
    fireEvent.click(screen.getByRole("gridcell", { name }));
  };
  await screen.findByRole("gridcell", { name: "Oslo" });
  press("Oslo");
  await waitFor(() => {
    expect(sent(run)).toEqual([
      { version: 4, filters: {} },
      { version: 4, filters: { city: "Oslo" } },
    ]);
  });
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Oslo"] });
  // It says only what they pressed.
  expect(screen.getByText("Filtered by Oslo. Select it again to remove the filter.").getAttribute("role")).toBe(
    "status",
  );
  await screen.findByRole("gridcell", { name: "Oslo" });
  press("Oslo");
  await waitFor(() => {
    expect(sent(run)).toHaveLength(3);
  });
  expect(JSON.stringify(sent(run)[2])).not.toContain("Oslo");
  unmount();

  // The server sends no such click. If it did, the page would do nothing with it.
  const other = open({
    ...clicked("customer"),
    [run]: () => ndjson([columnsLine(["n", "text"]), ["Oslo"], ["Rome"], { row_count: 2, truncated: false }]),
  });
  await screen.findByRole("gridcell", { name: "Oslo" });
  press("Oslo");
  expect(readAddress(window.location.hash).values).toEqual({});
  expect(other.sent(run)).toHaveLength(1);
});

it("shows a filter that the link does not let change, and never sends a value for it", async () => {
  const country = {
    name: "country",
    label: "Country",
    type: "text" as const,
    default_value: "Italy",
    required: false,
    fixed: true,
  };
  const { sent } = open(
    {
      "GET /api/public/dashboard": () =>
        Response.json({
          ...dashboard,
          filters: [...dashboard.filters, country],
          cards: [{ ...card, filters: ["city", "country"] }],
        }),
    },
    { hash: "#the-token?city=Oslo&country=France" },
  );
  expect((await screen.findByRole("region", { name: "Fixed filters" })).textContent).toBe(
    "This link does not let you change this filter:CountryItaly",
  );
  expect(screen.queryByLabelText(/^Country/)).toBeNull();
  expect(await screen.findByText("7")).toBeDefined();
  expect(sent(run)).toEqual([{ version: 4, filters: { city: "Oslo" } }]);
});

it("says on a card that it does not follow a filter that has a value, also one that nobody can change", async () => {
  const country = {
    name: "country",
    label: "Country",
    type: "text" as const,
    default_value: "IT",
    required: false,
    fixed: true,
  };
  const other: SharedCard = { ...card, key: "k3", title: "Stock", filters: ["country"] };
  open(
    {
      "GET /api/public/dashboard": () =>
        Response.json({ ...dashboard, filters: [...dashboard.filters, country], cards: [card, other, note] }),
      "POST /api/public/cards/k3/run": () => rows("8"),
    },
    { hash: "#the-token?city=Rome" },
  );
  await screen.findByText("8");
  const said = (name: string) => within(screen.getByRole("region", { name })).queryByText(/^Not filtered/)?.textContent;
  expect([said("Orders"), said("Stock"), said("Note")]).toEqual([
    "Not filtered by Country",
    "Not filtered by City",
    undefined,
  ]);
  expect(screen.getByText("All cards except Stock")).toBeDefined();
});

it("does not say that a filter acts on a card whose question lost the parameter, and still sends the value, which that card refuses", async () => {
  const lost: SharedCard = { ...card, key: "k3", title: "Stock", outdated_filters: ["city"] };
  const { sent } = open(
    {
      "GET /api/public/dashboard": () => Response.json({ ...dashboard, cards: [card, lost, note] }),
      "POST /api/public/cards/k3/run": () =>
        Response.json({ error: { code: "query_failed", message: "This card cannot be shown now." } }, { status: 422 }),
    },
    { hash: "#the-token?city=Rome" },
  );
  await screen.findByText("This card cannot be shown now.");
  expect(within(screen.getByRole("region", { name: "Stock" })).getByText("Not filtered by City")).toBeDefined();
  expect(screen.getByText("All cards except Stock")).toBeDefined();
  expect(sent("POST /api/public/cards/k3/run")).toEqual([{ version: 4, filters: { city: "Rome" } }]);
});

it("keeps one text that looks like a list as it is", async () => {
  const { sent } = open({}, { hash: `#the-token?city=${encodeURIComponent('["a","b"]')}` });
  expect((await screen.findByLabelText<HTMLInputElement>(/^City/)).value).toBe('["a","b"]');
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: '["c","d"]' } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => {
    expect(sent(run)).toHaveLength(2);
  });
  expect(sent(run)[1]).toEqual({ version: 4, filters: { city: '["c","d"]' } });
});

it("searches the lists of the filters with its token, and sends several values", async () => {
  const search = "POST /api/public/filters/city/choices";
  const filters = [
    {
      name: "city",
      label: "City",
      type: "text" as const,
      default_value: null,
      multiple: true,
      required: false,
      choices: { from: "" as const, hidden: true },
    },
  ];
  const { sent } = open(
    {
      "GET /api/public/dashboard": () => Response.json({ ...dashboard, filters }),
      [search]: () =>
        Response.json({
          choices: [
            { value: "Oslo", label: "Oslo" },
            { value: "Rome", label: "Rome" },
          ],
          selected: [],
          more: false,
        }),
    },
    { hash: "#the-token?city=Oslo" },
  );
  fireEvent.click(await screen.findByRole("button", { name: "City: Oslo" }));
  fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
  fireEvent.click(screen.getByRole("button", { name: "Done" }));
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => {
    expect(sent(run)).toHaveLength(2);
  });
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
  open({
    [run]: () => ndjson([columnsLine(["n", "integer"]), ["7"], { row_count: 1, truncated: false, has_gaps: true }]),
  });
  expect(await screen.findByText("Some periods without rows are missing")).toBeDefined();
});

it("loads the dashboard again if it changed", async () => {
  let version = 4;
  const server = open({
    "GET /api/public/dashboard": () => Response.json({ ...dashboard, version }),
    [run]: (body) => {
      version = 5;
      return (body as { version: number }).version === 5
        ? rows("8")
        : Response.json(
            { error: { code: "dashboard_changed", message: "This was changed just now." } },
            { status: 409 },
          );
    },
  });
  expect(await screen.findByText("8")).toBeDefined();
  expect(server.sent(run)).toEqual([
    { version: 4, filters: {} },
    { version: 5, filters: {} },
  ]);
});

it("shows what went wrong with one card, and the others", async () => {
  open({
    [run]: () =>
      ndjson([
        { state: "running" },
        { row_count: 0, truncated: false, error: { code: "card_failed", message: "This card cannot be shown now." } },
      ]),
  });
  const failed = await screen.findByRole("region", { name: "Orders" });
  expect(await within(failed).findByText("This card cannot be shown now.")).toBeDefined();
  expect(screen.getByText("<b>Paid</b> orders")).toBeDefined();
});

it("comes again by itself when too many people look", async () => {
  vi.spyOn(Math, "random").mockReturnValue(0);
  let attempts = 0;
  open({
    [run]: () =>
      ++attempts === 1
        ? Response.json({ error: { code: "busy", message: "Many people." } }, { status: 429 })
        : rows("9"),
  });
  expect(await screen.findByText("9")).toBeDefined();
  expect(attempts).toBe(2);
});

it("names one card by its title", async () => {
  open(
    { "GET /api/public/dashboard": () => Response.json({ ...dashboard, name: "", description: "", cards: [card] }) },
    { embedded: true },
  );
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
  const { sent } = open(
    {
      "GET /api/public/dashboard": () =>
        Response.json({
          ...dashboard,
          tabs: [
            { key: "x", name: "Orders" },
            { key: "y", name: "More" },
          ],
          cards: [
            { ...card, tab: "x" },
            { ...card, key: "k3", title: "Costs", tab: "y" },
            { ...note, tab: "y", format: "markdown", body: "**Paid** [orders](/dashboards/1)" },
          ],
        } satisfies SharedDashboard),
      [other]: () => rows("8"),
    },
    { hash: "#the-token?city=Oslo" },
  );
  expect(await screen.findByText("7")).toBeDefined();
  expect(sent(other)).toEqual([]);
  fireEvent.click(screen.getByRole("tab", { name: "More" }));
  expect(await screen.findByText("8")).toBeDefined();
  expect(screen.getByRole("link", { name: "orders" }).getAttribute("target")).toBe("_blank");
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Oslo"], "tab-id": ["y"] });
  // The filters are for all tabs, and leave the open one alone.
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => {
    expect(sent(other)).toHaveLength(2);
  });
  expect(readAddress(window.location.hash).values).toEqual({ city: ["Rome"], "tab-id": ["y"] });
  expect(sent(run)).toHaveLength(1);
  fireEvent.click(screen.getByRole("tab", { name: "Orders" }));
  await waitFor(() => {
    expect(sent(run)).toEqual([
      { version: 4, filters: { city: "Oslo" } },
      { version: 4, filters: { city: "Rome" } },
    ]);
  });
});

it("runs the cards on the screen first, also when the filters change", async () => {
  const keys = ["a", "b", "c", "d", "e"];
  const scrollTo = placeCards(keys);
  const asked: string[] = [];
  open({
    "GET /api/public/dashboard": () =>
      Response.json({
        ...dashboard,
        cards: keys.map((key, y) => ({ ...card, key, title: key, y })),
      } satisfies SharedDashboard),
    ...Object.fromEntries(
      keys.map((key) => [
        `POST /api/public/cards/${key}/run`,
        () => {
          asked.push(key);
          return rows(key.toUpperCase());
        },
      ]),
    ),
  });
  expect(await screen.findByText("E")).toBeDefined();
  expect(asked).toEqual(keys);
  scrollTo("d");
  fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
  await waitFor(() => {
    expect(asked).toHaveLength(10);
  });
  expect(asked.slice(5)).toEqual(["d", "c", "e", "b", "a"]);
  vi.restoreAllMocks();
});

it("writes and reads addresses", () => {
  for (const address of [
    { token: "t", values: {} },
    { token: "t", values: { a: ["1"], b: ["x?y#z&=%"], c: ['["a","b"]'], d: ["a", "b"] } },
  ]) {
    expect(readAddress(writeAddress(address))).toEqual(address);
  }
  expect(readAddress("")).toEqual({ token: "", values: {} });
});

describe("with a token of another site", () => {
  const signedRun = "POST /api/embed/cards/k1/run";
  const encode = (value: object) =>
    btoa(String.fromCharCode(...new TextEncoder().encode(JSON.stringify(value))))
      .replaceAll("+", "-")
      .replaceAll("/", "_")
      .replaceAll("=", "");
  const tokenFor = (customer: string, mark: string) =>
    `${encode({ alg: "HS256" })}.${encode({ embed: "e1", filters: { customer }, iat: 1000, exp: 1300 })}.${mark}`;
  const expired = () => Response.json({ error: { code: "embed_expired", message: "Too long." } }, { status: 401 });
  const tokenOf = (options: RequestInit | undefined) => new Headers(options?.headers).get("Plotgres-Embed") ?? "";
  const around = { postMessage: vi.fn() };
  const say = (
    data: unknown,
    { origin = "https://portal.example", source = around }: { origin?: string; source?: object } = {},
  ) => {
    act(() => {
      window.dispatchEvent(Object.assign(new Event("message"), { data, origin, source }));
    });
  };

  function openSigned(changes: Parameters<typeof serve>[0] = {}, hash = `#${tokenFor("Zoë", "one")}`) {
    window.history.replaceState(null, "", `/embed/signed${hash}`);
    const server = serve({
      "GET /api/embed/dashboard": () => Response.json({ ...dashboard, embed_origins: ["https://portal.example"] }),
      [signedRun]: () => rows("7"),
      ...changes,
    });
    return { ...server, ...render(<SharedPage embedded signed />) };
  }

  beforeEach(() => {
    around.postMessage.mockClear();
    vi.spyOn(window, "parent", "get").mockReturnValue(around as unknown as Window);
  });
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("sends the token only in its own header", async () => {
    openSigned({}, `#${tokenFor("Zoë", "one")}?city=Oslo&customer=Bob`);
    expect(await screen.findByText("7")).toBeDefined();
    for (const [path, options] of vi.mocked(fetch).mock.calls) {
      expect(path).toMatch(/^\/api\/embed\//);
      expect(tokenOf(options)).toBe(tokenFor("Zoë", "one"));
      expect(new Headers(options?.headers).has("Plotgres-Link")).toBe(false);
      expect(typeof options?.body === "string" ? options.body : "").not.toContain("Bob");
    }
  });

  it("asks for the pictures below a map with its token, and again with a new one", async () => {
    showMakers();
    const good = tokenFor("Zoë", "two");
    const visualization = { ...tableVisualization, type: "map" as const, x_column: "place" };
    const { sent } = openSigned({
      "GET /api/embed/dashboard": () =>
        Response.json({ ...dashboard, embed_origins: ["https://portal.example"], cards: [{ ...card, visualization }] }),
      [signedRun]: () =>
        ndjson([
          columnsLine(["place", "geometry"]),
          ['{"type":"Point","coordinates":[1,2]}'],
          { row_count: 1, truncated: false },
        ]),
      "GET /api/embed/map": () =>
        tokenOf(vi.mocked(fetch).mock.lastCall?.[1]) === good
          ? Response.json({ tiles_url: "/tiles/{z}/{x}/{y}.png", attribution: "© Example" })
          : expired(),
    });
    await waitFor(() => {
      expect(around.postMessage).toHaveBeenCalledWith({ type: "plotgres:token-needed" }, "*");
    });
    say({ type: "plotgres:token", token: good });
    expect(await screen.findByText(/© Example/)).toBeDefined();
    expect(sent("GET /api/embed/map")).toHaveLength(2);
    expect(sent("GET /api/public/map")).toHaveLength(0);
  });

  it("asks the page around it for a new token, and goes on with that", async () => {
    let good = tokenFor("Zoë", "one");
    const server = openSigned({
      [signedRun]: () => (tokenOf(vi.mocked(fetch).mock.lastCall?.[1]) === good ? rows("7") : expired()),
    });
    expect(await screen.findByText("7")).toBeDefined();
    good = tokenFor("Zoë", "two");
    fireEvent.change(screen.getByLabelText(/^City/), { target: { value: "Rome" } });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    await waitFor(() => {
      expect(around.postMessage).toHaveBeenCalledWith({ type: "plotgres:token-needed" }, "*");
    });
    const loaded = server.sent("GET /api/embed/dashboard").length;
    say({ type: "plotgres:token", token: tokenFor("Zoë", "stranger") }, { origin: "https://evil.example" });
    say({ type: "plotgres:token", token: tokenFor("Zoë", "sibling") }, { source: window });
    say({ type: "plotgres:token", token: 7 });
    expect(server.sent(signedRun)).toHaveLength(2);
    say({ type: "plotgres:token", token: good });
    await waitFor(() => {
      expect(server.sent(signedRun)).toHaveLength(3);
    });
    expect(server.sent(signedRun).at(-1)).toEqual({ version: 4, filters: { city: "Rome" } });
    // The dashboard stays as it is.
    expect(server.sent("GET /api/embed/dashboard")).toHaveLength(loaded);
  });

  it("keeps the open tab with a new token for the same visitor, and forgets it for another one", async () => {
    const other = "POST /api/embed/cards/k3/run";
    const { sent } = openSigned({
      "GET /api/embed/dashboard": () =>
        Response.json({
          ...dashboard,
          embed_origins: ["https://portal.example"],
          tabs: [
            { key: "x", name: "Orders" },
            { key: "y", name: "More" },
          ],
          cards: [
            { ...card, tab: "x" },
            { ...card, key: "k3", title: "Costs", tab: "y" },
          ],
        } satisfies SharedDashboard),
      [other]: () => rows("8"),
    });
    expect(await screen.findByText("7")).toBeDefined();
    expect(sent(other)).toEqual([]);
    say({ type: "plotgres:token", token: tokenFor("Zoë", "two") });
    fireEvent.click(screen.getByRole("tab", { name: "More" }));
    expect(await screen.findByText("8")).toBeDefined();
    expect(sent(other)).toEqual([{ version: 4, filters: {} }]);
    expect(tokenOf(vi.mocked(fetch).mock.lastCall?.[1])).toBe(tokenFor("Zoë", "two"));
    expect(readAddress(window.location.hash)).toEqual({ token: tokenFor("Zoë", "two"), values: { "tab-id": ["y"] } });
    say({ type: "plotgres:token", token: tokenFor("Bob", "three") });
    await waitFor(() => {
      expect(readAddress(window.location.hash)).toEqual({ token: tokenFor("Bob", "three"), values: {} });
    });
    expect(await screen.findByText("7")).toBeDefined();
    expect(screen.queryByText("8")).toBeNull();
  });

  it("throws everything away if the new token is for somebody else", async () => {
    let release: () => void = () => undefined;
    let count = 0;
    openSigned({
      "GET /api/embed/dashboard": async () => {
        if (++count > 1) {
          await new Promise<void>((resolve) => {
            release = resolve;
          });
        }
        return Response.json({ ...dashboard, embed_origins: ["https://portal.example"] });
      },
      [signedRun]: () => rows(count > 1 ? "8" : "7"),
    });
    expect(await screen.findByText("7")).toBeDefined();
    say({ type: "plotgres:token", token: tokenFor("Bob", "two") });
    await waitFor(() => {
      expect(count).toBe(2);
    });
    expect(screen.queryByText("7")).toBeNull();
    expect(readAddress(window.location.hash)).toEqual({ token: tokenFor("Bob", "two"), values: {} });
    release();
    expect(await screen.findByText("8")).toBeDefined();
  });

  it("shows nothing once the token has ended and no other comes", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      let ended = false;
      openSigned({
        "GET /api/embed/dashboard": () =>
          ended
            ? expired()
            : Response.json({ ...dashboard, refresh_seconds: 60, embed_origins: ["https://portal.example"] }),
        [signedRun]: () => (ended ? expired() : rows("7")),
      });
      expect(await screen.findByText("7")).toBeDefined();
      ended = true;
      await act(() => vi.advanceTimersByTimeAsync(80_000));
      expect(await screen.findByText("This has been open for too long")).toBeDefined();
      expect(screen.queryByText("7")).toBeNull();
      // A token that comes later helps.
      ended = false;
      say({ type: "plotgres:token", token: tokenFor("Zoë", "late") });
      expect(await screen.findByText("7")).toBeDefined();
    } finally {
      vi.useRealTimers();
    }
  });

  it("asks before the token ends", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      openSigned();
      expect(await screen.findByText("7")).toBeDefined();
      expect(around.postMessage).not.toHaveBeenCalledWith({ type: "plotgres:token-needed" }, "*");
      await act(() => vi.advanceTimersByTimeAsync(151_000));
      expect(around.postMessage).toHaveBeenCalledWith({ type: "plotgres:token-needed" }, "*");
    } finally {
      vi.useRealTimers();
    }
  });

  it("does not speak of a link when it cannot be shown", async () => {
    openSigned({ "GET /api/embed/dashboard": gone });
    expect(await screen.findByText("This dashboard is not available")).toBeDefined();
    expect(screen.queryByText(/link/i)).toBeNull();
  });
});
