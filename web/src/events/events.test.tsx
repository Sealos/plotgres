import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import type { Card, Dashboard } from "../api/types";
import type { ChartEvent } from "../charts/events";
import { tableVisualization } from "../questions/visualization";
import { routes as pages } from "../routes";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve } from "../test/server";
import type { EventList, WrittenEvent } from "./types";
import { fromFields, toFields } from "./words";

// It draws on a canvas, which jsdom does not have.
vi.mock("../charts/ChartCanvas", () => ({ default: ({ events }: { events: readonly ChartEvent[] }) => <p>Events: {events.map(({ name }) => name).join(", ")}</p> }));

const ada = { id: "u1", name: "Ada" };
const top = "00000000-0000-4000-8000-000000000001";
const drawn = `GET /api/events?folder=${top}`;
const release: WrittenEvent = { id: "e1", name: "Release", description: "The new shop", day: "2026-03-12", folder_id: top, author: ada, outside: false };
const secret: WrittenEvent = { ...release, id: "e2", name: "Secret", description: "", folder_id: "personal" };
const list: EventList = {
  events: [release, secret], more: false, more_questions: false,
  questions: [
    { id: "s1", question: { id: "q8", name: "Releases" }, time_column: "day", name_column: "name", folder_id: top, author: ada },
    { id: "s2", question: { id: "q9", name: "Campaigns" }, time_column: "day", name_column: "name", folder_id: top, author: ada },
  ],
};
const chart = testQuestion({ visualization: { ...tableVisualization, type: "line", x_column: "day", series: [{ column: "n", label: "", color: null }] } });
const cardOf = (id: string, question = chart): Card => ({ id, kind: "question", status: "ready", title: id, question, x: 0, y: 0, width: 6, height: 4 });
const board = (changes: Partial<Dashboard> = {}): Dashboard => ({
  id: "d1", name: "Sales", description: "", refresh_seconds: null, version: 1, created_by: ada, updated_at: "2026-01-31T12:00:00Z",
  folder_id: top, owner: ada, tags: [], filters: [], cards: [cardOf("a"), cardOf("b"), cardOf("c")], ...changes,
});
const rows = () => ndjson([sourceLine(3), columnsLine(["day", "date"], ["n", "integer"]), ["2026-03-11", "1"], ["2026-03-12", "2"], ["2026-03-13", "3"], lastLine]);

function open(path: string, more: Record<string, Handler> = {}, role = "editor", dashboard = board()) {
  const server = serve({
    "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role }),
    "GET /api/folders": () => Response.json({ folders: [{ id: top, name: "Team", parent_id: null }] }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "GET /api/dashboards/d1/share-links": () => Response.json({ enabled: true, embed_origins: [], public: false, private: false, fixed_filters: [], blocked_cards: [], links: [] }),
    "GET /api/dashboards/d1/audience": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/public-tables": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/embed": () => Response.json({ enabled: false, embed_origins: [], private: false, filters: [], embed: null }),
    ...Object.fromEntries(["a", "b", "c"].map((id) => [`POST /api/dashboards/d1/cards/${id}/run`, rows])),
    "GET /api/events": () => Response.json(list),
    [drawn]: () => Response.json(list),
    "POST /api/event-questions/s1/run": () => Response.json({ events: [{ name: "Version 2", description: "", day: "2026-03-12" }], more: true, skipped: 1 }),
    "POST /api/event-questions/s2/run": () => Response.json({ error: { code: "query_failed", message: "It took too long." } }, { status: 422 }),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: [path] })} />);
  return server;
}
const press = (name: string | RegExp, role = "button") => { fireEvent.click(screen.getByRole(role, { name })); };
const fill = (label: string | RegExp, value: string) => { fireEvent.change(screen.getByLabelText(label), { target: { value } }); };

beforeEach(() => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
});

it("loads the events once for all charts of a dashboard, and says what is missing", async () => {
  const { sent } = open("/dashboards/d1");
  expect(await screen.findAllByText("Events: Release, Secret, Version 2")).toHaveLength(3);
  expect(sent(drawn)).toHaveLength(1);
  expect(sent("POST /api/event-questions/s1/run")).toHaveLength(1);
  expect(sent("POST /api/event-questions/s2/run")).toHaveLength(1);
  const notes = within(await screen.findByRole("note", { name: "About the events" }));
  expect(notes.getByText("Only the first 1 events of Releases are shown.")).toBeDefined();
  expect(notes.getByText("1 row of Releases is left out, without a name or a date.")).toBeDefined();
  expect(notes.getByText("The events of Campaigns could not be loaded. It took too long.")).toBeDefined();
});

it("says nothing about a question that somebody may not see any more", async () => {
  open("/dashboards/d1", { "POST /api/event-questions/s2/run": () => Response.json({ error: { code: "not_found", message: "This does not exist." } }, { status: 404 }) });
  expect(await screen.findAllByText("Events: Release, Secret, Version 2")).toHaveLength(3);
  expect(screen.queryByText(/Campaigns/)).toBeNull();
});

it.each<[string, Dashboard]>([
  ["that hides them", board({ hide_events: true })],
  ["whose questions hide them", board({ cards: [cardOf("a", { ...chart, visualization: { ...chart.visualization, hide_events: true } })] })],
  ["without a chart over time", board({ cards: [cardOf("a", testQuestion())] })],
])("asks for no events on a dashboard %s", async (_, dashboard) => {
  const { sent } = open("/dashboards/d1", {}, "editor", dashboard);
  await waitFor(() => { expect(screen.getByText(/^Updated/)).toBeDefined(); });
  if (dashboard.cards[0]?.question?.visualization.type === "line") {
    expect((await screen.findAllByText("Events:")).length).toBe(dashboard.cards.length);
  }
  expect(sent(drawn)).toEqual([]);
});

it("lets editors make, change and delete an event", async () => {
  const { sent } = open("/events", {
    "POST /api/events": () => Response.json(release, { status: 201 }),
    "PUT /api/events/e1": () => Response.json({ error: { code: "not_owner", message: "Only its author and administrators can make this private." } }, { status: 403 }),
    "DELETE /api/events/e1": () => new Response(null, { status: 204 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "New event" }));
  await screen.findByLabelText("Folder");
  press("Save");
  expect(await screen.findByText("Say what happened, for example Release 2.0.")).toBeDefined();
  expect(sent("POST /api/events")).toEqual([]);
  fill("Name", " Launch ");
  fill("Day", "2026-03-20");
  press("Save");
  await waitFor(() => { expect(sent("POST /api/events")).toEqual([{ name: "Launch", description: "", day: "2026-03-20", folder_id: top }]); });
  await waitFor(() => { expect(screen.queryByRole("dialog")).toBeNull(); });

  press("More for Release");
  press("Change", "menuitem");
  await screen.findByLabelText("Folder");
  expect(screen.getByLabelText<HTMLInputElement>("Day").value).toBe("2026-03-12");
  fill("Folder", "personal");
  press("Save");
  expect(await screen.findByText("Only its author and administrators can make this private.")).toBeDefined();
  press("Cancel");

  press("More for Release");
  press("Delete", "menuitem");
  fireEvent.click(await screen.findByRole("button", { name: "Delete event" }));
  await waitFor(() => { expect(sent("DELETE /api/events/e1")).toHaveLength(1); });
});

it("gives viewers the list and nothing to change", async () => {
  open("/events", {}, "viewer");
  expect(await screen.findByText("Release")).toBeDefined();
  expect(screen.getAllByText(/^(12 Mar|Mar 12,) 2026$/)).toHaveLength(2);
  expect(screen.queryByRole("button", { name: "New event" })).toBeNull();
  expect(screen.queryByRole("button", { name: /^More for/ })).toBeNull();
});

it("changes which columns of a question are events", async () => {
  const { sent } = open("/events", {
    "GET /api/questions/q8": () => Response.json(testQuestion({ id: "q8", name: "Releases" })),
    "POST /api/questions/q8/run": () => ndjson([sourceLine(3), columnsLine(["n", "integer"], ["day", "date"], ["sent", "timestamp with time zone"], ["title", "text"]), lastLine]),
    "PUT /api/event-questions/s1": () => Response.json(list.questions[0]),
  });
  fireEvent.click(await screen.findByRole("button", { name: "More for Releases" }));
  press("Change", "menuitem");
  const when = await screen.findByLabelText<HTMLSelectElement>("When");
  expect([...when.options].map(({ value }) => value)).toEqual(["day", "sent"]);
  // The column that it had is gone, so the first text is suggested.
  expect(screen.getByLabelText<HTMLSelectElement>("Name").value).toBe("title");
  await screen.findByLabelText("Folder");
  press("Save");
  await waitFor(() => { expect(sent("PUT /api/event-questions/s1")).toEqual([{ question_id: "q8", time_column: "day", name_column: "title", folder_id: top }]); });
});

it("shows visitors nothing unless somebody chooses it, and names what they will see", async () => {
  const { sent } = open("/dashboards/d1", {
    "POST /api/dashboards/d1/share-links": () => Response.json({ error: { code: "events_changed", message: "One of these events was moved or deleted meanwhile. Look at the list again." } }, { status: 409 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
  const choice = await screen.findByLabelText<HTMLInputElement>("Visitors may see events");
  expect(choice.checked).toBe(false);
  expect(screen.queryByRole("list", { name: "Events that visitors see" })).toBeNull();
  const make = async () => {
    const button = screen.getByRole("button", { name: "Make public link" });
    await waitFor(() => { expect(button.getAttribute("aria-disabled")).not.toBe("true"); });
    await act(async () => { fireEvent.click(button); await Promise.resolve(); });
  };
  await make();
  await waitFor(() => { expect(sent("POST /api/dashboards/d1/share-links")).toEqual([{ card_id: null, expires_in_days: 30 }]); });
  await screen.findByText(/moved or deleted meanwhile/);
  fireEvent.click(choice);
  // Neither what is private nor what comes from a question.
  const shown = screen.getByRole("list", { name: "Events that visitors see" });
  expect(shown.textContent).toMatch(/2026: Release, The new shop$/);
  await make();
  await waitFor(() => { expect(sent("POST /api/dashboards/d1/share-links")[1]).toEqual({ card_id: null, expires_in_days: 30, event_ids: ["e1"] }); });
});

it("reads a time where the reader is", () => {
  const at = new Date(2026, 2, 12, 9, 5).toISOString();
  expect(toFields({ at })).toEqual({ day: "2026-03-12", time: "09:05" });
  expect(fromFields("2026-03-12", "09:05")).toEqual({ at });
  // The form has no seconds, and the event keeps them.
  expect(fromFields("2026-03-12", "09:05", { at: at.replace(":00.000Z", ":30.000Z") })).toEqual({ at: at.replace(":00.000Z", ":30.000Z") });
  expect(toFields({ day: "2026-03-12" })).toEqual({ day: "2026-03-12", time: "" });
  expect(fromFields("2026-03-12", "")).toEqual({ day: "2026-03-12" });
});
