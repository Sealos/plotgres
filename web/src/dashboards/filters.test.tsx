import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { Card, Dashboard, DashboardFilter, Parameter } from "../api/types";
import { routes as pages } from "../routes";
import { clearDrafts } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { writeList } from "../sql/several";
import { type Handler, serve } from "../test/server";
import { rebase, rebaseFilters, sharedName, toDashboardInput, toEdited } from "./cards";
import {
  addressOfQuestion,
  filteredCards,
  givenTo,
  listFrom,
  outdatedCards,
  putFilter,
  removeFilter,
  suggestFilter,
  targetsOn,
  toFields,
  valuesFor,
  valuesIn,
  withValuesIn,
} from "./filters";
import { describeUnfiltered, reachOf } from "./reach";
import { summaryOf } from "./values";

const parameter = (name: string, changes: Partial<Parameter> = {}): Parameter => ({
  name,
  label: "",
  type: "text",
  default_value: null,
  required: false,
  ...changes,
});
const filter = (name: string, changes: Partial<DashboardFilter> = {}): DashboardFilter => ({
  id: `f-${name}`,
  name,
  label: "",
  type: "text",
  default_value: null,
  locked: false,
  ...changes,
});
/** One that is not saved yet. */
const unsaved = (name: string, changes: Partial<DashboardFilter> = {}): DashboardFilter => ({
  name,
  label: "",
  type: "text",
  default_value: null,
  locked: false,
  ...changes,
});
const card = (id: string, y: number, parameters: readonly Parameter[], mappings: Card["mappings"] = []): Card => ({
  x: 0,
  y,
  width: 6,
  height: 4,
  id,
  kind: "question",
  status: "ready",
  title: id,
  question: testQuestion({ id: `q-${id}`, parameters }),
  mappings,
});

const orders = card(
  "Orders",
  0,
  [parameter("city"), parameter("since", { type: "date", required: true })],
  [
    { parameter: "city", filter: "city" },
    { parameter: "since", filter: "since" },
  ],
);
const places = card("Places", 4, [parameter("city"), parameter("size", { type: "integer" })]);
const filters = [filter("city", { label: "City" }), filter("since", { type: "date" })];

describe("filters", () => {
  it("are fields if they do something, and required if a card needs them", () => {
    expect(toFields([...filters, filter("unused")], [orders, places])).toEqual([
      { name: "city", label: "City", type: "text", defaultValue: null, required: false },
      { name: "since", label: "", type: "date", defaultValue: null, required: true },
    ]);
  });

  it("say which cards they change, unless that is all of them, and name nothing hidden", () => {
    const hidden: Card = { x: 0, y: 8, width: 6, height: 4, id: "h", kind: "question", status: "no_access" };
    const names = filters.map(({ name }) => name);
    const only = { filtered: ["Orders"], others: ["Places"] };
    expect(reachOf(names, filteredCards(filters, [orders, places, hidden]))).toEqual({ city: only, since: only });
    expect(reachOf(names, filteredCards(filters, [orders, hidden]))).toEqual({});
    // Each filter for itself: one that reaches every card says nothing.
    const cityOnly = card("Shops", 8, [parameter("city")], [{ parameter: "city", filter: "city" }]);
    expect(reachOf(names, filteredCards(filters, [orders, cityOnly]))).toEqual({
      since: { filtered: ["Orders"], others: ["Shops"] },
    });
    // A mapping that does not fit any more filters nothing.
    const outdated = card("Old", 8, [parameter("city", { type: "integer" })], [{ parameter: "city", filter: "city" }]);
    expect(reachOf(["city"], filteredCards(filters, [orders, outdated]))).toEqual({
      city: { filtered: ["Orders"], others: ["Old"] },
    });
    // Nor does one of two: then the card refuses the value.
    const half = card(
      "Half",
      8,
      [parameter("city")],
      [
        { parameter: "city", filter: "city" },
        { parameter: "town", filter: "city" },
      ],
    );
    expect(reachOf(["city"], filteredCards(filters, [orders, half]))).toEqual({
      city: { filtered: ["Orders"], others: ["Half"] },
    });
  });

  it("are named on the cards that do not follow them, while they have a value", () => {
    const cards = filteredCards(filters, [orders, places]);
    const fields = toFields(filters, [orders, places]);
    expect(describeUnfiltered(fields, {}, cards)).toEqual(new Map());
    expect(describeUnfiltered(fields, { city: "Rome" }, cards)).toEqual(new Map([["Places", "Not filtered by City"]]));
    expect(describeUnfiltered(fields, { city: "Rome", since: "2026-01-31" }, cards)).toEqual(
      new Map([["Places", "Not filtered by City, since"]]),
    );
    // A default is a value too.
    expect(
      describeUnfiltered(
        fields.map((field) => (field.name === "city" ? { ...field, defaultValue: "Rome" } : field)),
        {},
        cards,
      ),
    ).toEqual(new Map([["Places", "Not filtered by City"]]));
    // Two with the same label are told apart.
    const alike = [filter("city", { label: "City" }), filter("town", { label: "City" })].map(({ name, label }) => ({
      name,
      label,
      type: "text" as const,
      defaultValue: null,
      required: false,
    }));
    expect(describeUnfiltered(alike, { town: "Rome" }, cards).get("Places")).toBe("Not filtered by City (town)");
    expect(summaryOf(alike, { city: "Oslo", town: "Rome" })).toBe("City (city): Oslo · City (town): Rome");
    // Also on a tab where it acts on no card: paper and the full screen have its value at the top.
    expect(describeUnfiltered(fields, { city: "Rome" }, filteredCards(filters, [places]))).toEqual(
      new Map([["Places", "Not filtered by City"]]),
    );
  });

  it("have their values in the address, which keeps everything else", () => {
    const address = new URLSearchParams("city=Rome&other=1&since=");
    expect(valuesIn(address, filters)).toEqual({ city: "Rome" });
    expect(withValuesIn(address, filters, { since: "2026-01-31", city: "" }).toString()).toBe(
      "other=1&since=2026-01-31",
    );
    expect(valuesFor([{ parameter: "x", filter: "city" }], { city: "Rome", since: "2026-01-31" }, filters)).toEqual({
      city: "Rome",
    });
  });

  it("can have several values, which the address has one after the other", () => {
    const several = [filter("city", { multiple: true, default_values: ["Oslo", "Bern"] })];
    const values = valuesIn(new URLSearchParams("city=Rome&x=1&city=&city=a%2Cb&city=Rome"), several);
    expect(values).toEqual({ city: '["Rome","a,b"]' });
    expect(withValuesIn(new URLSearchParams("city=Rome&x=1"), several, values).toString()).toBe(
      "x=1&city=Rome&city=a%2Cb",
    );
    expect(withValuesIn(new URLSearchParams("city=Rome&x=1&city=Oslo"), several, { city: '["Bern"]' }).toString()).toBe(
      "city=Bern&x=1",
    );
    expect(valuesFor([{ parameter: "x", filter: "city" }], values, several)).toEqual({ city: ["Rome", "a,b"] });
    expect(givenTo([{ parameter: "x", filter: "city" }], {}, several)).toEqual({ x: '["Oslo","Bern"]' });
    const taking = card("Several", 0, [parameter("city", { multiple: true })], [{ parameter: "city", filter: "city" }]);
    expect(toFields(several, [taking])).toEqual([
      { name: "city", label: "", type: "text", defaultValue: '["Oslo","Bern"]', required: false, multiple: true },
    ]);
    expect(outdatedCards(filter("city", { multiple: true }), [toEdited(orders)])).toEqual(["Orders"]);
    expect(outdatedCards(filter("city"), [toEdited(taking)])).toEqual([]);
  });

  it("go along to the question of a card, by the names of its parameters", () => {
    const several = card(
      "Several",
      0,
      [parameter("towns", { multiple: true }), parameter("since", { type: "date" })],
      [
        { parameter: "towns", filter: "city" },
        { parameter: "since", filter: "since" },
      ],
    );
    const listed = [filter("city", { multiple: true }), filter("since", { type: "date", default_value: "2026-01-31" })];
    expect(addressOfQuestion(orders, { city: "Rome & Oslo", unused: "x" }, filters)).toBe(
      "/questions/q-Orders?city=Rome+%26+Oslo",
    );
    expect(addressOfQuestion(places, { city: "Rome" }, filters)).toBe("/questions/q-Places");
    const address = addressOfQuestion(several, { city: writeList(["Rome", "Oslo"]) }, listed);
    expect(address).toBe("/questions/q-Several?towns=Rome&towns=Oslo&since=2026-01-31");
    expect(valuesIn(new URLSearchParams(address.split("?")[1]), several.question?.parameters ?? [])).toEqual({
      towns: writeList(["Rome", "Oslo"]),
      since: "2026-01-31",
    });
    // One value for a parameter that can have several.
    const single = valuesIn(
      new URLSearchParams(addressOfQuestion(several, { city: "Rome" }, [filter("city")]).split("?")[1]),
      several.question?.parameters ?? [],
    );
    expect(single).toEqual({ towns: writeList(["Rome"]) });
  });

  it("count as other values if only the default changes", () => {
    const mappings = [
      { parameter: "x", filter: "city" },
      { parameter: "y", filter: "constructor" },
    ];
    const given = (fallback: string, values = {}) =>
      givenTo(mappings, values, [filter("city", { default_value: fallback }), filter("constructor")]);
    expect(given("Rome")).toEqual({ x: "Rome" });
    expect(given("Oslo", { city: "Bern" })).toEqual({ x: "Bern" });
  });

  it("are suggested for the parameters that have none", () => {
    const cards = [
      toEdited(card("A", 0, [parameter("city", { label: "Town", default_value: "Rome" })])),
      toEdited(places),
    ];
    const { filter: suggested, chosen } = suggestFilter([], cards);
    expect(suggested).toEqual({ name: "city", label: "Town", type: "text", default_value: "Rome" });
    const { filters: next, cards: mapped } = putFilter({ filters: [], cards }, suggested, new Set(chosen));
    expect(targetsOn(mapped).map((target) => target.filter)).toEqual(["city", "city", undefined]);
    // The next one is about what is left.
    expect(suggestFilter(next, mapped).filter).toMatchObject({ name: "size", type: "integer" });
  });

  it("start with the list of their parameter, which knows its connection and the other filters", () => {
    const choices = {
      from: "column" as const,
      schema: "public",
      table: "places",
      value_column: "city",
      depends_on: [
        { on: "land", target: "country" },
        { on: "size", target: "size" },
      ],
    };
    const question = testQuestion({
      parameters: [
        parameter("city", { choices }),
        parameter("land"),
        parameter("size"),
        parameter("hidden", { choices: { from: "", hidden: true } }),
      ],
    });
    expect(listFrom(question, "city", [{ parameter: "land", filter: "country" }])).toEqual({
      ...choices,
      connection_id: question.connection.id,
      depends_on: [{ on: "country", target: "country" }],
    });
    expect(listFrom(question, "hidden")).toBeUndefined();
    expect(listFrom(question, "land")).toBeUndefined();
  });

  it("follow the other filters that their lists depend on", () => {
    const city = filter("city", {
      choices: { from: "question", question_id: "q", depends_on: [{ on: "since", target: "day" }] },
    });
    const state = { filters: [city, filter("since", { type: "date" })], cards: [] };
    expect(
      putFilter(state, filter("start", { type: "date" }), new Set(), "since").filters[0]?.choices?.depends_on,
    ).toEqual([{ on: "start", target: "day" }]);
    expect(removeFilter(state, "since").filters[0]?.choices?.depends_on).toEqual([]);
  });

  it("take their mappings with them when they are renamed or removed, and touch no other card", () => {
    const state = { filters, cards: [orders, places].map(toEdited) };
    const chosen = new Set(
      targetsOn(state.cards)
        .filter((target) => target.filter === "city")
        .map(({ key }) => key),
    );
    const renamed = putFilter(state, unsaved("town"), chosen, "city");
    expect(renamed.filters.map(({ id, name }) => [id, name])).toEqual([
      ["f-city", "town"],
      ["f-since", "since"],
    ]);
    expect(renamed.cards[0]?.mappings).toEqual([
      { parameter: "city", filter: "town" },
      { parameter: "since", filter: "since" },
    ]);
    expect(renamed.cards[1]).toBe(state.cards[1]);
    expect(removeFilter(state, "city").cards[0]?.mappings).toEqual([{ parameter: "since", filter: "since" }]);
  });

  it("say which cards they do not fit any more", () => {
    const changed = [toEdited({ ...orders, question: testQuestion({ parameters: [parameter("since")] }) })];
    expect(filters.map((each) => outdatedCards(each, changed))).toEqual([["Orders"], ["Orders"]]);
    expect(filters.map((each) => outdatedCards(each, [toEdited(orders)]))).toEqual([[], []]);
  });

  it("are saved without what only this page needs", () => {
    const details = { name: "Sales", description: "", refresh_seconds: null };
    const input = toDashboardInput(
      { ...details, filters: [...filters, unsaved("new")], known: ["f-city", "f-gone"] },
      [toEdited(orders)],
      1,
    );
    expect(input.filters?.[0]).toEqual({
      id: "f-city",
      name: "city",
      label: "City",
      type: "text",
      default_value: null,
    });
    expect(input.filters?.[2]).not.toHaveProperty("id");
    expect(input.known_filters).toEqual(["f-city", "f-gone"]);
    expect(input.cards[0]).toMatchObject({ id: "Orders", mappings: orders.mappings });
    // A draft from before there were filters changes none.
    expect("filters" in toDashboardInput(details, [], 1)).toBe(false);
  });

  it("are recognised by their id over a newer version, and leave locked ones as they are", () => {
    const locked = [filter("town", { id: "f-city", label: "Theirs", locked: true }), filter("new", { locked: true })];
    const theirs = { ...orders, mappings: [{ parameter: "city", filter: "new" }] };
    // My mapping to the filter that is locked now goes, also under its old name.
    const mine = {
      ...places,
      mappings: [
        { parameter: "city", filter: "city" },
        { parameter: "size", filter: "since" },
      ],
    };
    expect(
      rebase([orders, mine].map(toEdited), { filters: locked, cards: [theirs] }, { filters }).map(
        ({ id, mappings }) => ({ id, mappings }),
      ),
    ).toEqual([
      {
        id: "Orders",
        mappings: [
          { parameter: "city", filter: "new" },
          { parameter: "since", filter: "since" },
        ],
      },
      { id: undefined, mappings: [{ parameter: "size", filter: "since" }] },
    ]);
    // Only the server knows whether the date is gone or hidden.
    expect(
      rebaseFilters(
        { filters, known: ["f-city", "f-since", "f-gone"] },
        { filters: [...locked, filter("gone"), filter("added")] },
      ),
    ).toEqual([locked[0], filters[1], locked[1], filter("added")]);
    expect(sharedName(rebaseFilters({ filters: [unsaved("new")] }, { filters: locked }))).toBe("new");
  });
});

const settled = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve));
  });
const rows = () => ndjson([sourceLine(3), columnsLine(["n", "text"]), ["1"], lastLine]);
const ordersRun = "POST /api/dashboards/d1/cards/Orders/run";
const placesRun = "POST /api/dashboards/d1/cards/Places/run";

function start(path: string, more: Record<string, Handler> = {}) {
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
    updated_at: "2026-01-31T12:00:00Z",
    filters,
    cards: [orders, places],
  };
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    [ordersRun]: rows,
    [placesRun]: rows,
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { dashboard, router, ...server };
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const type = (label: RegExp, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};
const field = (label: RegExp) => screen.getByLabelText<HTMLInputElement>(label).value;

beforeEach(() => {
  clearDrafts();
});

describe("the filters of an open dashboard", () => {
  it("say which cards they leave out, below the field and on these cards once there is a value", async () => {
    const { dashboard } = start("/dashboards/d1?city=Rome", {
      "GET /api/dashboards/d1": () => Response.json({ ...dashboard, cards: [orders, places, card("Shops", 8, [])] }),
      "POST /api/dashboards/d1/cards/Shops/run": rows,
    });
    const names = async (text: RegExp) => {
      const button = (await screen.findAllByRole("button", { name: text }))[0];
      expect(button?.getAttribute("aria-expanded")).toBe("false");
      if (button !== undefined) {
        fireEvent.click(button);
      }
      expect(button?.getAttribute("aria-expanded")).toBe("true");
      return within(screen.getByRole("group", { name: "Cards and City" }))
        .getAllByRole("listitem")
        .map(({ textContent }) => textContent);
    };
    expect(await names(/^Filters 1 of 3 cards$/)).toEqual(["Places", "Shops", "Orders"]);
    const region = (name: string) => within(screen.getByRole("region", { name }));
    expect(region("Places").getByText("Not filtered by City")).toBeDefined();
    expect(region("Orders").queryByText(/^Not filtered/)).toBeNull();
    press("Reset");
    await waitFor(() => {
      expect(screen.queryByText("Not filtered by City", { selector: "section p" })).toBeNull();
    });
  });

  it("name a card whose question lost their parameter since the dashboard was loaded, once an answer brings the newer one", async () => {
    const fed = { ...places, mappings: [{ parameter: "city", filter: "city" }] };
    const { dashboard } = start("/dashboards/d1", {
      "GET /api/dashboards/d1": () =>
        Response.json({
          ...dashboard,
          filters: [filter("city", { label: "City" })],
          cards: [{ ...orders, mappings: [{ parameter: "city", filter: "city" }] }, fed],
        }),
      [placesRun]: () => ndjson([sourceLine(4), columnsLine(["n", "text"]), ["1"], lastLine]),
      "GET /api/questions/q-Places": () => Response.json(testQuestion({ id: "q-Places", version: 4, parameters: [] })),
    });
    expect(await screen.findByText("All cards except Places")).toBeDefined();
    // It has no value, so the rows are what they say.
    expect(screen.queryByText(/^Not filtered by/)).toBeNull();
  });

  it("are refused with a value by a card whose question lost their parameter", async () => {
    const message = "The filter City does not fit this card any more, because its question changed.";
    const fed = { ...places, mappings: [{ parameter: "city", filter: "city" }] };
    const { dashboard, sent } = start("/dashboards/d1?city=Rome", {
      "GET /api/dashboards/d1": () => Response.json({ ...dashboard, cards: [orders, fed] }),
      [placesRun]: () => Response.json({ error: { code: "filter_outdated", message } }, { status: 422 }),
    });
    expect(await within(await screen.findByRole("region", { name: "Places" })).findByText(message)).toBeDefined();
    expect(sent(placesRun)).toEqual([{ version: 1, filters: { city: "Rome" } }]);
  });

  it("lead to the questions while none of them asks for a value", async () => {
    const built = {
      ...card("Shops", 8, []),
      question: testQuestion({ id: "q-Shops", name: "All shops", kind: "builder", parameters: [] }),
    };
    const { dashboard } = start("/dashboards/d1/edit", {
      "GET /api/dashboards/d1": () =>
        Response.json({ ...dashboard, filters: [], cards: [built, { ...built, id: "again" }] }),
      "POST /api/dashboards/d1/cards/Shops/run": rows,
      "POST /api/dashboards/d1/cards/again/run": rows,
    });
    fireEvent.click(await screen.findByRole("button", { name: "Filters" }));
    const dialog = within(await screen.findByRole("dialog", { name: "Filters" }));
    expect(dialog.getAllByRole("link").map((link) => [link.textContent, link.getAttribute("href")])).toEqual([
      ["All shops", "/questions/q-Shops"],
    ]);
    expect(dialog.getByText("Ask for this value each time")).toBeDefined();
    expect(dialog.queryByText(/^In SQL/)).toBeNull();
    expect(dialog.queryByText(/^Save this dashboard first/)).toBeNull();
    expect(dialog.queryByRole("button", { name: "Add filter" })).toBeNull();
    // Leaving would lose what is not saved.
    fireEvent.click(dialog.getByRole("button", { name: "Done" }));
    fireEvent.click(screen.getAllByRole("button", { name: /^More for Shops/ })[0] ?? document.body);
    fireEvent.click(screen.getAllByRole("menuitem", { name: "Remove" })[0] ?? document.body);
    press("Filters");
    expect(await screen.findByText(/^Save this dashboard first/)).toBeDefined();
  });

  it("come from the address, and run only the cards that they are for", async () => {
    const { router, sent } = start("/dashboards/d1?city=Rome&since=2026-01-31&x=1");
    await screen.findByRole("form", { name: "Filters" });
    await waitFor(() => {
      expect(sent(placesRun)).toEqual([{ version: 1, filters: {} }]);
    });
    expect(sent(ordersRun)).toEqual([{ version: 1, filters: { city: "Rome", since: "2026-01-31" } }]);
    expect(field(/^City/)).toBe("Rome");

    type(/^City/, "Oslo");
    await settled();
    expect(sent(ordersRun)).toHaveLength(1);
    fireEvent.submit(screen.getByRole("form", { name: "Filters" }));
    await waitFor(() => {
      expect(sent(ordersRun)).toHaveLength(2);
    });
    expect(sent(ordersRun)[1]).toEqual({ version: 1, filters: { city: "Oslo", since: "2026-01-31" } });
    expect(sent(placesRun)).toHaveLength(1);
    expect(new URLSearchParams(router.state.location.search).toString()).toBe("city=Oslo&since=2026-01-31&x=1");

    await act(() => router.navigate(-1));
    await waitFor(() => {
      expect(sent(ordersRun)).toHaveLength(3);
    });
    expect(field(/^City/)).toBe("Rome");
    expect(sent(ordersRun)[2]).toEqual(sent(ordersRun)[0]);
  });

  it("keep what is being typed while the dashboard refreshes", async () => {
    const { sent } = start("/dashboards/d1?since=2026-01-31");
    await screen.findByRole("form", { name: "Filters" });
    type(/^City/, "Osl");
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });
    press("Refresh");
    await waitFor(() => {
      expect(sent(ordersRun)).toHaveLength(2);
    });
    expect(field(/^City/)).toBe("Osl");
  });

  it("are not applied if one is missing or wrong, and can be reset", async () => {
    const { router, sent } = start("/dashboards/d1?city=Rome&since=yesterday");
    await screen.findByRole("form", { name: "Filters" });
    // Someone may have written it by hand.
    expect(screen.getByText("Enter a date such as 2026-01-31.")).toBeDefined();
    press("Reset");
    await waitFor(() => {
      expect(router.state.location.search).toBe("");
    });
    expect(field(/^City/)).toBe("");
    type(/^City/, "Oslo");
    fireEvent.blur(screen.getByLabelText(/^City/));
    expect(await screen.findByText("Enter a value.")).toBeDefined();
    await settled();
    expect(router.state.location.search).toBe("");
    expect(sent(ordersRun).at(-1)).toEqual({ version: 1, filters: {} });
  });

  it("count at once if they are chosen, and say which days a period means", async () => {
    const asked = {
      ...orders,
      question: testQuestion({ parameters: [parameter("p", { type: "period" })] }),
      mappings: [{ parameter: "p", filter: "period" }],
    };
    const { dashboard, router, routes, sent } = start("/dashboards/d1?period=last-month");
    routes["GET /api/dashboards/d1"] = () =>
      Response.json({ ...dashboard, filters: [filter("period", { label: "Period", type: "period" })], cards: [asked] });
    routes[ordersRun] = () =>
      ndjson([
        { ...sourceLine(3), periods: { p: { start: "2025-12-01", end: "2026-01-01" } } },
        columnsLine(["n", "text"]),
        ["1"],
        lastLine,
      ]);
    expect(await screen.findByText("1 Dec 2025 to 31 Dec 2025")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Period: Last month" }));
    press("Yesterday");
    await waitFor(() => {
      expect(sent(ordersRun).at(-1)).toEqual({ version: 1, filters: { period: "yesterday" } });
    });
    expect(router.state.location.search).toBe("?period=yesterday");
  });

  it("wait for a button once a card took long", async () => {
    const slow = () => ndjson([sourceLine(3), columnsLine(["n", "text"]), ["1"], { ...lastLine, duration_ms: 6000 }]);
    const { sent } = start("/dashboards/d1?since=2026-01-31", { [placesRun]: slow });
    await screen.findByRole("button", { name: "Apply" });
    type(/^City/, "Oslo");
    fireEvent.blur(screen.getByLabelText(/^City/));
    await settled();
    expect(sent(ordersRun)).toHaveLength(1);
    press("Apply");
    await waitFor(() => {
      expect(sent(ordersRun)).toHaveLength(2);
    });
  });

  it("mark rows of earlier values until the new ones are there", async () => {
    const { routes } = start("/dashboards/d1?since=2026-01-31");
    const region = await screen.findByRole("region", { name: "Orders" });
    await within(region).findByRole("grid");
    const isMarked = () => region.querySelector("[data-outdated]") !== null;
    expect(isMarked()).toBe(false);
    let answer: (response: Response) => void = () => undefined;
    routes[ordersRun] = () =>
      new Promise((resolve) => {
        answer = resolve;
      });
    type(/^City/, "Oslo");
    fireEvent.blur(screen.getByLabelText(/^City/));
    await waitFor(() => {
      expect(isMarked()).toBe(true);
    });
    answer(rows());
    await waitFor(() => {
      expect(isMarked()).toBe(false);
    });
  });

  const conflict = () =>
    Response.json(
      { error: { code: "version_conflict", message: "Someone else changed this dashboard." } },
      { status: 409 },
    );

  it("are loaded again if someone else changed the dashboard, and keep their values", async () => {
    const { dashboard, router, routes, sent } = start("/dashboards/d1?city=Rome&since=2026-01-31");
    routes[ordersRun] = (body) => ((body as { version: number }).version === 1 ? conflict() : rows());
    // The second card fails later, after the dashboard was loaded again.
    routes[placesRun] = routes[ordersRun];
    let loads = 0;
    routes["GET /api/dashboards/d1"] = () => {
      loads += 1;
      return Response.json(
        loads === 1
          ? dashboard
          : {
              ...dashboard,
              version: 2,
              filters: [filter("city", { default_value: "Oslo" }), filter("from", { type: "date" })],
              cards: [{ ...orders, mappings: [{ parameter: "city", filter: "city" }] }, places],
            },
      );
    };
    const region = await screen.findByRole("region", { name: "Orders" });
    await within(region).findByRole("grid");
    await settled();
    expect(loads).toBe(2);
    expect(sent(ordersRun)).toEqual([
      { version: 1, filters: { city: "Rome", since: "2026-01-31" } },
      { version: 2, filters: { city: "Rome" } },
    ]);
    expect(field(/^City/i)).toBe("Rome");
    expect(router.state.location.search).toContain("city=Rome");
  });

  it("are loaded again only once if that does not help", async () => {
    const { sent } = start("/dashboards/d1?since=2026-01-31", { [ordersRun]: conflict });
    await waitFor(() => {
      expect(sent(ordersRun)).toHaveLength(2);
    });
    expect(await screen.findByText("Someone else changed this dashboard.")).toBeDefined();
    await settled();
    expect(sent(ordersRun)).toHaveLength(2);
  });

  it("can have a time with an offset, which does not keep others from being applied", async () => {
    const at = {
      ...orders,
      question: testQuestion({ parameters: [parameter("city"), parameter("at", { type: "timestamp" })] }),
      mappings: [
        { parameter: "at", filter: "at" },
        { parameter: "city", filter: "city" },
      ],
    };
    const { dashboard, routes, sent } = start(`/dashboards/d1?at=${encodeURIComponent("2026-01-31T09:30+02:00")}`);
    routes["GET /api/dashboards/d1"] = () =>
      Response.json({
        ...dashboard,
        filters: [filter("city", { label: "City" }), filter("at", { label: "At", type: "timestamp" })],
        cards: [at],
      });
    await screen.findByRole("form", { name: "Filters" });
    expect(field(/^At/)).toBe("2026-01-31T09:30+02:00");
    type(/^City/, "Oslo");
    fireEvent.blur(screen.getByLabelText(/^City/));
    await waitFor(() => {
      expect(sent(ordersRun).at(-1)).toEqual({ version: 1, filters: { at: "2026-01-31T09:30+02:00", city: "Oslo" } });
    });
  });

  it("stay in the address while the dashboard is edited, where they can be changed", async () => {
    const { dashboard, router, routes, sent } = start("/dashboards/d1?since=2026-01-31");
    routes["PUT /api/dashboards/d1"] = () => Response.json({ ...dashboard, version: 2 });
    fireEvent.click(await screen.findByRole("link", { name: "Edit" }));
    fireEvent.click(await screen.findByRole("button", { name: "Filters" }));
    press("Add filter");
    // Of what is left: the city of the second card, whose name is taken, and its size.
    expect(field(/^Name in the address/)).toBe("size");
    press("Back");
    press("Edit City");
    expect(screen.getByText(/2 parameters have another type/)).toBeDefined();
    fireEvent.click(screen.getByRole("checkbox", { name: "city in Places" }));
    fireEvent.input(screen.getByLabelText(/^Name in the address/), { target: { value: "since" } });
    press("Apply");
    expect(await screen.findByText("Another filter has this name.")).toBeDefined();
    fireEvent.input(screen.getByLabelText(/^Name in the address/), { target: { value: "town" } });
    press("Apply");
    expect(within(screen.getByRole("listitem", { name: "City" })).getByText(/^Changes /)).toBeDefined();
    press("Done");
    press("Save");
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/dashboards/d1");
    });
    expect(router.state.location.search).toBe("?since=2026-01-31");
    expect(sent("PUT /api/dashboards/d1")).toMatchObject([
      {
        filters: [
          { id: "f-city", name: "town", label: "City" },
          { id: "f-since", name: "since" },
        ],
        known_filters: ["f-city", "f-since"],
        cards: [
          { mappings: [{ parameter: "city", filter: "town" }, { parameter: "since" }] },
          { mappings: [{ parameter: "city", filter: "town" }] },
        ],
      },
    ]);
  });

  /** Changes something, and saves it over what somebody else saved meanwhile. */
  async function replaceTheirs(theirs: Partial<Dashboard>, more: Record<string, Handler>, change: () => void) {
    const page = start("/dashboards/d1/edit?since=2026-01-31", more);
    await screen.findByRole("button", { name: "Filters" });
    change();
    page.routes["PUT /api/dashboards/d1"] = (body) =>
      (body as { version: number }).version === 1
        ? Response.json({ error: { code: "version_conflict", message: "Changed." } }, { status: 409 })
        : Response.json({ ...page.dashboard, version: 3 });
    page.routes["GET /api/dashboards/d1"] = () => Response.json({ ...page.dashboard, version: 2, ...theirs });
    press("Save");
    fireEvent.click(await screen.findByRole("button", { name: "Replace theirs with mine" }));
    return page;
  }
  const addFilter = (name: string) => () => {
    press("Filters");
    press("Add filter");
    fireEvent.input(screen.getByLabelText(/^Name in the address/), { target: { value: name } });
    fireEvent.submit(screen.getByLabelText(/^Name in the address/));
    press("Done");
  };

  it("lose only the mappings that do not fit any more if their card is added again", async () => {
    const { sent } = await replaceTheirs(
      { cards: [places] },
      {
        "GET /api/questions/q-Orders": () =>
          Response.json(
            testQuestion({ id: "q-Orders", version: 4, parameters: [parameter("since", { type: "date" })] }),
          ),
      },
      addFilter("size"),
    );
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1")).toHaveLength(2);
    });
    expect(sent("PUT /api/dashboards/d1")[1]).toMatchObject({
      version: 2,
      cards: [{ question_id: "q-Orders", mappings: [{ parameter: "since", filter: "since" }] }, { id: "Places" }],
    });
    expect((await screen.findAllByText(/because its question changed: City on Orders\./)).length).toBeGreaterThan(0);
  });

  it("are not replaced by one with the same name that somebody else added", async () => {
    const { sent } = await replaceTheirs(
      { filters: [...filters, filter("size", { type: "integer", locked: true })] },
      {},
      addFilter("size"),
    );
    expect(await screen.findByText(/Someone else added a filter named size/)).toBeDefined();
    expect(sent("PUT /api/dashboards/d1")).toHaveLength(1);
  });

  it("stay with their mappings if somebody else added them, and are removed if this person did it", async () => {
    const theirs = { ...places, mappings: [{ parameter: "size", filter: "size" }] };
    const { sent } = await replaceTheirs(
      { filters: [...filters, filter("size", { type: "integer" })], cards: [orders, theirs] },
      {},
      () => {
        press("Filters");
        press("Remove City");
        press("Done");
      },
    );
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1")).toHaveLength(2);
    });
    expect(sent("PUT /api/dashboards/d1")[1]).toMatchObject({
      filters: [{ id: "f-since" }, { id: "f-size" }],
      known_filters: ["f-city", "f-since"],
      cards: [
        { id: "Orders", mappings: [{ parameter: "since" }] },
        { id: "Places", mappings: theirs.mappings },
      ],
    });
  });

  it("can be renamed if they were locked, are gone, and somebody else took their name", async () => {
    const page = start("/dashboards/d1/edit");
    const locked = { ...page.dashboard, filters: [filter("city", { label: "City", locked: true }), filters[1]] };
    page.routes["GET /api/dashboards/d1"] = () => Response.json(locked);
    fireEvent.click(await screen.findByRole("button", { name: "Filters" }));
    expect(screen.queryByRole("button", { name: "Edit City" })).toBeNull();
    press("Remove since");
    press("Done");
    page.routes["PUT /api/dashboards/d1"] = () =>
      Response.json({ error: { code: "version_conflict", message: "Changed." } }, { status: 409 });
    page.routes["GET /api/dashboards/d1"] = () =>
      Response.json({ ...locked, version: 2, filters: [filter("city", { id: "other" })] });
    press("Save");
    fireEvent.click(await screen.findByRole("button", { name: "Replace theirs with mine" }));
    await screen.findByText(/Someone else added a filter named city/);
    press("Filters");
    expect(await screen.findByRole("button", { name: "Edit City" })).toBeDefined();
  });

  it("are taken back if they became locked without a newer version", async () => {
    const { dashboard, routes, sent } = start("/dashboards/d1/edit");
    fireEvent.click(await screen.findByRole("button", { name: "Filters" }));
    press("Remove City");
    press("Done");
    addFilter("size")();
    routes["PUT /api/dashboards/d1"] = () =>
      Response.json({ error: { code: "filter_locked", message: "Locked." } }, { status: 403 });
    const locked = filter("city", { label: "City", locked: true });
    routes["GET /api/dashboards/d1"] = () => Response.json({ ...dashboard, filters: [locked, filters[1]] });
    press("Save");
    await screen.findByText(/so it is as before/);
    routes["PUT /api/dashboards/d1"] = () => Response.json({ ...dashboard, version: 2 });
    press("Save");
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1")).toHaveLength(2);
    });
    expect(sent("PUT /api/dashboards/d1")[1]).toMatchObject({
      filters: [{ id: "f-since" }, { name: "size" }, { id: "f-city" }],
      cards: [{ mappings: orders.mappings }, {}],
    });
  });
});
