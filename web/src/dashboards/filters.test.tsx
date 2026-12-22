import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { Card, Dashboard, DashboardFilter, Parameter } from "../api/types";
import { routes as pages } from "../routes";
import { clearDrafts } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";
import { rebase, rebaseFilters, toDashboardInput, toEdited } from "./cards";
import { givenTo, outdatedCards, putFilter, removeFilter, suggestFilter, targetsOn, toFields, valuesFor, valuesIn, withValuesIn } from "./filters";

const parameter = (name: string, changes: Partial<Parameter> = {}): Parameter => ({ name, label: "", type: "text", default_value: null, required: false, ...changes });
const filter = (name: string, changes: Partial<DashboardFilter> = {}): DashboardFilter => ({ name, label: "", type: "text", default_value: null, locked: false, ...changes });
const card = (id: string, y: number, parameters: readonly Parameter[], mappings: Card["mappings"] = []): Card => ({
  x: 0, y, width: 6, height: 4, id, kind: "question", status: "ready", title: id, question: testQuestion({ id: `q-${id}`, parameters }), mappings,
});

const orders = card("Orders", 0, [parameter("city"), parameter("since", { type: "date", required: true })], [
  { parameter: "city", filter: "city" }, { parameter: "since", filter: "since" },
]);
const places = card("Places", 4, [parameter("city"), parameter("size", { type: "integer" })]);
const filters = [filter("city", { label: "City" }), filter("since", { type: "date" })];

describe("filters", () => {
  it("are fields if they do something, and required if a card needs them", () => {
    expect(toFields([...filters, filter("unused")], [orders, places])).toEqual([
      { name: "city", label: "City", type: "text", defaultValue: null, required: false },
      { name: "since", label: "", type: "date", defaultValue: null, required: true },
    ]);
  });

  it("have their values in the address, which keeps everything else", () => {
    const address = new URLSearchParams("city=Rome&other=1&since=");
    expect(valuesIn(address, filters)).toEqual({ city: "Rome" });
    expect(withValuesIn(address, filters, { since: "2026-01-31", city: "" }).toString()).toBe("other=1&since=2026-01-31");
    expect(valuesFor([{ parameter: "x", filter: "city" }], { city: "Rome", since: "2026-01-31" })).toEqual({ city: "Rome" });
  });

  it("count as other values if only the default changes", () => {
    const mappings = [{ parameter: "x", filter: "city" }, { parameter: "y", filter: "constructor" }];
    const given = (fallback: string, values = {}) => givenTo(mappings, values, [filter("city", { default_value: fallback }), filter("constructor")]);
    expect(given("Rome")).toEqual({ x: "Rome" });
    expect(given("Oslo", { city: "Bern" })).toEqual({ x: "Bern" });
  });

  it("are suggested for the parameters that have none", () => {
    const cards = [toEdited(card("A", 0, [parameter("city", { label: "Town", default_value: "Rome" })])), toEdited(places)];
    const { filter: suggested, chosen } = suggestFilter([], cards);
    expect(suggested).toEqual({ name: "city", label: "Town", type: "text", default_value: "Rome" });
    const { filters: next, cards: mapped } = putFilter({ filters: [], cards }, suggested, new Set(chosen));
    expect(targetsOn(mapped).map((target) => target.filter)).toEqual(["city", "city", undefined]);
    // The next one is about what is left.
    expect(suggestFilter(next, mapped).filter).toMatchObject({ name: "size", type: "integer" });
  });

  it("take their mappings with them when they are renamed or removed, and touch no other card", () => {
    const state = { filters, cards: [orders, places].map(toEdited) };
    const chosen = new Set(targetsOn(state.cards).filter((target) => target.filter === "city").map(({ key }) => key));
    const renamed = putFilter(state, filter("town"), chosen, "city");
    expect(renamed.filters.map(({ name }) => name)).toEqual(["town", "since"]);
    expect(renamed.cards[0]?.mappings).toEqual([{ parameter: "city", filter: "town" }, { parameter: "since", filter: "since" }]);
    expect(renamed.cards[1]).toBe(state.cards[1]);
    expect(removeFilter(state, "city").cards[0]?.mappings).toEqual([{ parameter: "since", filter: "since" }]);
  });

  it("say which cards they do not fit any more", () => {
    const changed = [toEdited({ ...orders, question: testQuestion({ parameters: [parameter("since")] }) })];
    expect(filters.map((each) => outdatedCards(each, changed))).toEqual([["Orders"], ["Orders"]]);
    expect(filters.map((each) => outdatedCards(each, [toEdited(orders)]))).toEqual([[], []]);
  });

  it("are saved without what only this page needs, and leave locked ones as they are", () => {
    const details = { name: "Sales", description: "", refresh_seconds: null };
    const input = toDashboardInput({ ...details, filters }, [toEdited(orders)], 1);
    expect(input.filters?.[0]).toEqual({ name: "city", label: "City", type: "text", default_value: null });
    expect(input.cards[0]).toMatchObject({ id: "Orders", mappings: orders.mappings });
    // A draft from before there were filters changes none.
    expect("filters" in toDashboardInput(details, [], 1)).toBe(false);
    const locked = [filter("city", { label: "Theirs", locked: true }), filter("new", { locked: true })];
    const theirs = { ...orders, mappings: [{ parameter: "city", filter: "new" }] };
    expect(rebase([toEdited(orders), toEdited(places)], { filters: locked, cards: [theirs] }).map(({ id, mappings }) => ({ id, mappings }))).toEqual([
      { id: "Orders", mappings: [{ parameter: "city", filter: "new" }, { parameter: "since", filter: "since" }] },
      { id: undefined, mappings: [] },
    ]);
    expect(rebaseFilters(filters, { filters: [...locked, filter("gone")] })).toEqual([locked[0], filters[1], locked[1]]);
  });
});

const settled = () => act(async () => { await new Promise((resolve) => setTimeout(resolve)); });
const rows = () => ndjson([sourceLine(3), columnsLine(["n", "integer"]), ["1"], lastLine]);
const ordersRun = "POST /api/dashboards/d1/cards/Orders/run";
const placesRun = "POST /api/dashboards/d1/cards/Places/run";

function start(path: string, more: Record<string, Handler> = {}) {
  const dashboard: Dashboard = {
    id: "d1", name: "Sales", description: "", refresh_seconds: null, version: 1,
    created_by: { id: "u1", name: "Ada" }, updated_at: "2026-01-31T12:00:00Z", filters, cards: [orders, places],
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
const press = (name: string) => { fireEvent.click(screen.getByRole("button", { name })); };
const type = (label: RegExp, value: string) => { fireEvent.change(screen.getByLabelText(label), { target: { value } }); };
const field = (label: RegExp) => screen.getByLabelText<HTMLInputElement>(label).value;

beforeEach(() => { clearDrafts(); });

describe("the filters of an open dashboard", () => {
  it("come from the address, and run only the cards that they are for", async () => {
    const { router, sent } = start("/dashboards/d1?city=Rome&since=2026-01-31&x=1");
    await screen.findByRole("form", { name: "Filters" });
    await waitFor(() => { expect(sent(placesRun)).toEqual([{ filters: {} }]); });
    expect(sent(ordersRun)).toEqual([{ filters: { city: "Rome", since: "2026-01-31" } }]);
    expect(field(/^City/)).toBe("Rome");

    type(/^City/, "Oslo");
    await settled();
    expect(sent(ordersRun)).toHaveLength(1);
    fireEvent.submit(screen.getByRole("form", { name: "Filters" }));
    await waitFor(() => { expect(sent(ordersRun)).toHaveLength(2); });
    expect(sent(ordersRun)[1]).toEqual({ filters: { city: "Oslo", since: "2026-01-31" } });
    expect(sent(placesRun)).toHaveLength(1);
    expect(new URLSearchParams(router.state.location.search).toString()).toBe("city=Oslo&since=2026-01-31&x=1");

    await act(() => router.navigate(-1));
    await waitFor(() => { expect(sent(ordersRun)).toHaveLength(3); });
    expect(field(/^City/)).toBe("Rome");
    expect(sent(ordersRun)[2]).toEqual(sent(ordersRun)[0]);
  });

  it("keep what is being typed while the dashboard refreshes", async () => {
    const { sent } = start("/dashboards/d1?since=2026-01-31");
    await screen.findByRole("form", { name: "Filters" });
    type(/^City/, "Osl");
    await waitFor(() => { expect(screen.getByRole("button", { name: "Refresh" }).getAttribute("aria-busy")).toBeNull(); });
    press("Refresh");
    await waitFor(() => { expect(sent(ordersRun)).toHaveLength(2); });
    expect(field(/^City/)).toBe("Osl");
  });

  it("are not applied if one is missing or wrong, and can be reset", async () => {
    const { router, sent } = start("/dashboards/d1?city=Rome&since=yesterday");
    await screen.findByRole("form", { name: "Filters" });
    // Someone may have written it by hand.
    expect(screen.getByText("Enter a date such as 2026-01-31.")).toBeDefined();
    press("Reset");
    await waitFor(() => { expect(router.state.location.search).toBe(""); });
    expect(field(/^City/)).toBe("");
    type(/^City/, "Oslo");
    press("Apply");
    expect(await screen.findByText("Enter a value.")).toBeDefined();
    await settled();
    expect(router.state.location.search).toBe("");
    expect(sent(ordersRun).at(-1)).toEqual({ filters: {} });
  });

  it("mark rows of earlier values until the new ones are there", async () => {
    const { routes } = start("/dashboards/d1?since=2026-01-31");
    const region = await screen.findByRole("region", { name: "Orders" });
    await within(region).findByRole("grid");
    const isMarked = () => region.querySelector("[data-outdated]") !== null;
    expect(isMarked()).toBe(false);
    let answer: (response: Response) => void = () => undefined;
    routes[ordersRun] = () => new Promise((resolve) => { answer = resolve; });
    type(/^City/, "Oslo");
    press("Apply");
    await waitFor(() => { expect(isMarked()).toBe(true); });
    answer(rows());
    await waitFor(() => { expect(isMarked()).toBe(false); });
  });

  it("are loaded again, once, if someone else changed them", async () => {
    const refused = () => Response.json({ error: { code: "unknown_filter", message: "This card has no such filter." } }, { status: 422 });
    const { sent } = start("/dashboards/d1?city=Rome&since=2026-01-31", { [ordersRun]: refused });
    await waitFor(() => { expect(sent(ordersRun)).toHaveLength(2); });
    expect(await screen.findByText("This card has no such filter.")).toBeDefined();
    await settled();
    expect(sent(ordersRun)).toHaveLength(2);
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
    expect(within(screen.getByRole("listitem", { name: "City" })).getByText(/2 parameters/)).toBeDefined();
    press("Done");
    press("Save");
    await waitFor(() => { expect(router.state.location.pathname).toBe("/dashboards/d1"); });
    expect(router.state.location.search).toBe("?since=2026-01-31");
    expect(sent("PUT /api/dashboards/d1")).toMatchObject([{
      filters: [{ name: "town", label: "City" }, { name: "since" }],
      cards: [{ mappings: [{ parameter: "city", filter: "town" }, { parameter: "since" }] }, { mappings: [{ parameter: "city", filter: "town" }] }],
    }]);
  });
});
