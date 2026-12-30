import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
vi.mock("../charts/ChartCanvas", () => ({
  default: ({ events }: { events: readonly ChartEvent[] }) => (
    <p>Events: {events.map(({ name }) => name).join(", ")}</p>
  ),
}));

const ada = { id: "u1", name: "Ada" };
const top = "00000000-0000-4000-8000-000000000001";
const drawn = `GET /api/events?folder=${top}`;
const release: WrittenEvent = {
  id: "e1",
  name: "Release",
  description: "The new shop",
  day: "2026-03-12",
  folder_id: top,
  author: ada,
  outside: false,
  updated_at: "2026-03-13T08:00:00.123456Z",
};
const secret: WrittenEvent = { ...release, id: "e2", name: "Secret", description: "", folder_id: "personal" };
const list: EventList = {
  events: [release, secret],
  more: false,
  more_from_programs: false,
  more_questions: false,
  archived_questions: [],
  questions: [
    {
      id: "s1",
      question: { id: "q8", name: "Releases" },
      time_column: "day",
      name_column: "name",
      folder_id: top,
      author: ada,
    },
    {
      id: "s2",
      question: { id: "q9", name: "Campaigns" },
      time_column: "day",
      name_column: "name",
      folder_id: top,
      author: ada,
    },
  ],
};
const chart = testQuestion({
  visualization: {
    ...tableVisualization,
    type: "line",
    x_column: "day",
    series: [{ column: "n", label: "", color: null }],
  },
});
const cardOf = (id: string, question = chart): Card => ({
  id,
  kind: "question",
  status: "ready",
  title: id,
  question,
  x: 0,
  y: 0,
  width: 6,
  height: 4,
});
const board = (changes: Partial<Dashboard> = {}): Dashboard => ({
  id: "d1",
  name: "Sales",
  description: "",
  refresh_seconds: null,
  version: 1,
  created_by: ada,
  updated_at: "2026-01-31T12:00:00Z",
  folder_id: top,
  owner: ada,
  tags: [],
  filters: [],
  cards: [cardOf("a"), cardOf("b"), cardOf("c")],
  ...changes,
});
const rows = () =>
  ndjson([
    sourceLine(3),
    columnsLine(["day", "date"], ["n", "integer"]),
    ["2026-03-11", "1"],
    ["2026-03-12", "2"],
    ["2026-03-13", "3"],
    lastLine,
  ]);

function open(path: string, more: Record<string, Handler> = {}, role = "editor", dashboard = board()) {
  const server = serve({
    "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role }),
    "GET /api/folders": () => Response.json({ folders: [{ id: top, name: "Team", parent_id: null }] }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/dashboards/d1": () => Response.json(dashboard),
    "GET /api/dashboards/d1/share-links": () =>
      Response.json({
        enabled: true,
        embed_origins: [],
        public: false,
        private: false,
        fixed_filters: [],
        blocked_cards: [],
        links: [],
      }),
    "GET /api/dashboards/d1/audience": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/public-tables": () => Response.json({ connections: [] }),
    "GET /api/dashboards/d1/embed": () =>
      Response.json({ enabled: false, embed_origins: [], private: false, filters: [], embed: null }),
    ...Object.fromEntries(["a", "b", "c"].map((id) => [`POST /api/dashboards/d1/cards/${id}/run`, rows])),
    "GET /api/events": () => Response.json(list),
    [drawn]: () => Response.json(list),
    "POST /api/event-questions/s1/run": () =>
      Response.json({ events: [{ name: "Version 2", description: "", day: "2026-03-12" }], more: true, skipped: 1 }),
    "POST /api/event-questions/s2/run": () =>
      Response.json({ error: { code: "query_failed", message: "It took too long." } }, { status: 422 }),
    ...more,
  });
  render(<RouterProvider router={createMemoryRouter(pages, { initialEntries: [path] })} />);
  return server;
}
const press = (name: string | RegExp, role = "button") => {
  fireEvent.click(screen.getByRole(role, { name }));
};
const fill = (label: string | RegExp, value: string) => {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
};

beforeEach(() => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(600);
  vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(330);
});

it("says whose events are missing because of the archive, on charts and in the list", async () => {
  const withArchived =
    (...archived: { name?: string }[]) =>
    () =>
      Response.json({ ...list, questions: [], archived_questions: archived });
  open("/dashboards/d1", { [drawn]: withArchived({ name: "Campaigns" }) });
  expect(
    await screen.findByText(
      "The events of Campaigns are missing, because it is in the archive. An editor can restore it in the library.",
    ),
  ).toBeDefined();
  cleanup();
  open("/dashboards/d1", { [drawn]: withArchived({}) }, "viewer");
  expect(await screen.findByText(/^The events of a question are missing/)).toBeDefined();
  cleanup();
  open("/events", {
    "GET /api/events": () =>
      Response.json({
        ...list,
        events: [],
        questions: [],
        archived_questions: [{ name: "Campaigns" }, { name: "Releases" }],
      }),
  });
  expect(
    await screen.findByText(/^The events of Campaigns and Releases are missing, because they are in the archive\./),
  ).toBeDefined();
  expect(screen.getByText("No events yet")).toBeDefined();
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
  open("/dashboards/d1", {
    "POST /api/event-questions/s2/run": () =>
      Response.json({ error: { code: "not_found", message: "This does not exist." } }, { status: 404 }),
  });
  expect(await screen.findAllByText("Events: Release, Secret, Version 2")).toHaveLength(3);
  expect(screen.queryByText(/Campaigns/)).toBeNull();
});

it.each<[string, Dashboard]>([
  ["that hides them", board({ hide_events: true })],
  [
    "whose questions hide them",
    board({ cards: [cardOf("a", { ...chart, visualization: { ...chart.visualization, hide_events: true } })] }),
  ],
  ["without a chart over time", board({ cards: [cardOf("a", testQuestion())] })],
])("asks for no events on a dashboard %s", async (_, dashboard) => {
  const { sent } = open("/dashboards/d1", {}, "editor", dashboard);
  await waitFor(() => {
    expect(screen.getByText(/^Updated/)).toBeDefined();
  });
  if (dashboard.cards[0]?.question?.visualization.type === "line") {
    expect((await screen.findAllByText("Events:")).length).toBe(dashboard.cards.length);
  }
  expect(sent(drawn)).toEqual([]);
});

it("lets editors make, change and delete an event", async () => {
  const { sent } = open("/events", {
    "POST /api/events": () => Response.json(release, { status: 201 }),
    "PUT /api/events/e1": () =>
      Response.json(
        { error: { code: "not_owner", message: "Only its author and administrators can make this private." } },
        { status: 403 },
      ),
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
  await waitFor(() => {
    expect(sent("POST /api/events")).toEqual([{ name: "Launch", description: "", day: "2026-03-20", folder_id: top }]);
  });
  await waitFor(() => {
    expect(screen.queryByRole("dialog")).toBeNull();
  });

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
  await waitFor(() => {
    expect(sent("DELETE /api/events/e1")).toHaveLength(1);
  });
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
    "POST /api/questions/q8/run": () =>
      ndjson([
        sourceLine(3),
        columnsLine(["n", "integer"], ["day", "date"], ["sent", "timestamp with time zone"], ["title", "text"]),
        lastLine,
      ]),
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
  await waitFor(() => {
    expect(sent("PUT /api/event-questions/s1")).toEqual([
      { question_id: "q8", time_column: "day", name_column: "title", folder_id: top },
    ]);
  });
});

it("says which events are left out, of people and of programs", async () => {
  const sent: WrittenEvent = { ...release, id: "p1", name: "Build", by_program: true };
  open("/events", {
    "GET /api/events": () =>
      Response.json({ ...list, events: [release, secret, sent], questions: [], more_from_programs: true }),
  });
  expect(await screen.findByText("Of the events that programs sent, only the latest 1 are shown.")).toBeDefined();
  expect(screen.queryByText(/that people wrote, only/)).toBeNull();
  cleanup();
  open("/dashboards/d1", {
    [drawn]: () => Response.json({ ...list, events: [release, secret, sent], questions: [], more: true }),
  });
  expect(await screen.findByText("Of the events that people wrote, only the latest 2 are shown.")).toBeDefined();
  expect(screen.queryByText(/that programs sent, only/)).toBeNull();
});

it("offers what people wrote for visitors, however much programs sent", async () => {
  const flood = Array.from({ length: 300 }, (_, n): WrittenEvent => ({
    ...release,
    id: `p${String(n)}`,
    name: `Sent ${String(n)}`,
    day: "2090-01-01",
    by_program: true,
  }));
  open("/dashboards/d1", {
    [drawn]: () =>
      Response.json({
        ...list,
        events: [
          ...flood,
          { ...release, id: "p", name: "Of another program", author: { id: "x9", name: "Quiet" }, by_program: true },
          release,
        ],
        questions: [],
      }),
  });
  fireEvent.click(await screen.findByRole("button", { name: /^Share/ }));
  fireEvent.click(await screen.findByLabelText("Visitors may see events"));
  const shown = within(screen.getByRole("list", { name: "Events that visitors see" })).getAllByRole("listitem");
  expect(shown).toHaveLength(200);
  expect(shown[0]?.textContent).toContain("Release");
  expect(shown[2]?.textContent).toContain("Of another program");
  expect(screen.getByText(/first those that people wrote, then the latest of each program\.$/)).toBeDefined();
});

it("shows visitors nothing unless somebody chooses it, and names what they will see", async () => {
  const { sent } = open("/dashboards/d1", {
    "POST /api/dashboards/d1/share-links": () =>
      Response.json(
        {
          error: {
            code: "events_changed",
            message: "One of these events was changed, moved or deleted in the meantime. Look at the list again.",
          },
        },
        { status: 409 },
      ),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
  const choice = await screen.findByLabelText<HTMLInputElement>("Visitors may see events");
  expect(choice.checked).toBe(false);
  expect(screen.queryByRole("list", { name: "Events that visitors see" })).toBeNull();
  const make = async () => {
    const button = screen.getByRole("button", { name: "Create public link" });
    await waitFor(() => {
      expect(button.getAttribute("aria-disabled")).not.toBe("true");
    });
    await act(async () => {
      fireEvent.click(button);
      await Promise.resolve();
    });
  };
  await make();
  await waitFor(() => {
    expect(sent("POST /api/dashboards/d1/share-links")).toEqual([{ card_id: null, expires_in_days: 30 }]);
  });
  await screen.findByText(/moved or deleted in the meantime/);
  fireEvent.click(choice);
  // Neither what is private nor what comes from a question.
  const shown = screen.getByRole("list", { name: "Events that visitors see" });
  expect(shown.textContent).toMatch(/2026: Release, The new shop$/);
  await make();
  await waitFor(() => {
    expect(sent("POST /api/dashboards/d1/share-links")[1]).toEqual({
      card_id: null,
      expires_in_days: 30,
      events: [{ id: "e1", updated_at: "2026-03-13T08:00:00.123456Z" }],
    });
  });
});

/** Opens the form of an embed whose visitors see these events, on a dashboard with these events. */
async function changeEmbed(chosen: readonly { id: string; name: string }[], written: readonly WrittenEvent[]) {
  const embed = {
    id: "m1",
    saved_by: ada,
    saved_at: "2026-03-13T08:00:00Z",
    works: true,
    left_out: [],
    removable: true,
    filters: [{ filter_id: "f1", signed: true, name: "customer" }],
    events: chosen.map((event) => ({ ...event, description: "", day: "2026-03-12" })),
  };
  const answer = {
    enabled: true,
    embed_origins: ["https://portal.example"],
    private: false,
    filters: [{ id: "f1", name: "customer", title: "Customer" }],
    embed,
  };
  const server = open("/dashboards/d1", {
    "GET /api/dashboards/d1/embed": () => Response.json(answer),
    "PUT /api/dashboards/d1/embed": () => Response.json(answer),
    [drawn]: () => Response.json({ ...list, events: written }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
  const section = within(await screen.findByRole("region", { name: "People who sign in at another site" }));
  fireEvent.click(await section.findByRole("button", { name: "Change" }));
  const save = async () => {
    fireEvent.click(section.getByRole("button", { name: "Save" }));
    await waitFor(() => {
      expect(server.sent("PUT /api/dashboards/d1/embed")).toHaveLength(1);
    });
    return (server.sent("PUT /api/dashboards/d1/embed")[0] as { events?: unknown }).events;
  };
  return { section, save };
}

it("adds no event to an embed that somebody changes for another reason", async () => {
  const { section, save } = await changeEmbed(
    [{ id: "e1", name: "Release" }],
    [{ ...release, id: "e3", name: "Acme leaves" }, release],
  );
  expect((await section.findByRole("list", { name: "Events that visitors do not see" })).textContent).toContain(
    "Acme leaves",
  );
  expect(section.getByRole("list", { name: "Events that visitors see" }).textContent).not.toContain("Acme leaves");
  // So the server keeps what it has, also what somebody else added meanwhile.
  expect(await save()).toBeUndefined();
});

it("adds the new events of an embed on request, as they were read", async () => {
  const { section, save } = await changeEmbed(
    [{ id: "e1", name: "Release" }],
    [{ ...release, id: "e3", name: "Campaign" }, release],
  );
  fireEvent.click(await section.findByLabelText("Show 1 event more"));
  expect(await save()).toEqual([{ id: "e1" }, { id: "e3", updated_at: release.updated_at }]);
});

it("keeps every chosen event when there are too many", async () => {
  const chosen = Array.from({ length: 199 }, (_, index) => ({
    id: `old ${String(index)}`,
    name: `Old ${String(index)}`,
  }));
  const { section, save } = await changeEmbed(chosen, [
    { ...release, id: "n1", name: "Newest" },
    { ...release, id: "n2", name: "Second" },
  ]);
  fireEvent.click(await section.findByLabelText("Show 1 event more"));
  const sent = (await save()) as readonly { id: string }[];
  expect(sent.map(({ id }) => id)).toEqual([...chosen.map(({ id }) => id), "n1"]);
});

it("keeps the events of an embed while it is not known which others there are", async () => {
  const { section, save } = await changeEmbed([{ id: "e1", name: "Release" }], []);
  expect(section.getByLabelText<HTMLInputElement>("Visitors may see events").checked).toBe(true);
  expect(await save()).toBeUndefined();
});

/** Opens the form of an embed. What visitors see changes while it is open, which the page learns when the first save is refused. */
async function embedThatChanges(
  before: readonly WrittenEvent[],
  after: readonly WrittenEvent[],
  writtenAfter: readonly WrittenEvent[],
) {
  let isRefused = true;
  const answer = (events: readonly WrittenEvent[]) => ({
    enabled: true,
    embed_origins: ["https://portal.example"],
    private: false,
    filters: [{ id: "f1", name: "customer", title: "Customer" }],
    embed: {
      id: "m1",
      saved_by: ada,
      saved_at: "2026-03-13T08:00:00Z",
      works: true,
      left_out: [],
      removable: true,
      filters: [{ filter_id: "f1", signed: true, name: "customer" }],
      events,
    },
  });
  const { sent } = open("/dashboards/d1", {
    "GET /api/dashboards/d1/embed": () => Response.json(answer(isRefused ? before : after)),
    "PUT /api/dashboards/d1/embed": () => {
      if (isRefused) {
        isRefused = false;
        return Response.json(
          {
            error: {
              code: "events_changed",
              message: "One of these events was changed, moved or deleted in the meantime. Look at the list again.",
            },
          },
          { status: 409 },
        );
      }
      return Response.json(answer(after));
    },
    [drawn]: () => Response.json({ ...list, events: isRefused ? [release, fresh] : writtenAfter }),
  });
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
  const section = within(await screen.findByRole("region", { name: "People who sign in at another site" }));
  fireEvent.click(await section.findByRole("button", { name: "Change" }));
  const save = async (times: number) => {
    fireEvent.click(section.getByRole("button", { name: "Save" }));
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1/embed")).toHaveLength(times);
    });
    return (sent("PUT /api/dashboards/d1/embed").at(-1) as { events?: unknown }).events;
  };
  return { section, save };
}
const fresh: WrittenEvent = { ...release, id: "e3", name: "Acme leaves" };

it("publishes nothing that nobody chose when all chosen events end while the form is open", async () => {
  const { section, save } = await embedThatChanges([release], [], [fresh]);
  await section.findByRole("list", { name: "Events that visitors do not see" });
  expect(await save(1)).toBeUndefined();
  expect(await section.findByText("Visitors do not see this event any more: Release.")).toBeDefined();
  expect(section.getByLabelText<HTMLInputElement>("Visitors may see events").checked).toBe(false);
  expect(await save(2)).toBeUndefined();
});

it("asks again for a choice if the new events are others by then", async () => {
  const { section, save } = await embedThatChanges(
    [release],
    [release],
    [release, fresh, { ...fresh, id: "e4", name: "Not read" }],
  );
  fireEvent.click(await section.findByLabelText("Show 1 event more"));
  expect(await save(1)).toEqual([{ id: "e1" }, { id: "e3", updated_at: fresh.updated_at }]);
  expect(await section.findByText("The events changed since you chose them.")).toBeDefined();
  expect(section.getByLabelText<HTMLInputElement>("Show 2 events more").checked).toBe(false);
  expect(await save(2)).toBeUndefined();
});

it("does not add what was written since somebody chose the events of a link", async () => {
  let written: readonly WrittenEvent[] = [release];
  const { sent } = open("/dashboards/d1", {
    [drawn]: () => Response.json({ ...list, events: written }),
    "POST /api/dashboards/d1/share-links": () => {
      written = [release, fresh];
      return Response.json({ error: { code: "events_changed", message: "Look at the list again." } }, { status: 409 });
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Share" }));
  fireEvent.click(await screen.findByLabelText("Visitors may see events"));
  const make = async (times: number) => {
    const button = screen.getByRole("button", { name: "Create public link" });
    await waitFor(() => {
      expect(button.getAttribute("aria-disabled")).not.toBe("true");
    });
    fireEvent.click(button);
    await waitFor(() => {
      expect(sent("POST /api/dashboards/d1/share-links")).toHaveLength(times);
    });
    return (sent("POST /api/dashboards/d1/share-links").at(-1) as { events?: unknown }).events;
  };
  expect(await make(1)).toEqual([{ id: "e1", updated_at: release.updated_at }]);
  expect(await screen.findByText("The events changed since you chose them.")).toBeDefined();
  expect(await make(2)).toBeUndefined();
});

it("shows no events any more once somebody turns them off", async () => {
  const { section, save } = await changeEmbed([{ id: "e1", name: "Release" }], [release]);
  fireEvent.click(section.getByLabelText("Visitors may see events"));
  expect(await save()).toEqual([]);
});

it("reads a time where the reader is", () => {
  const at = new Date(2026, 2, 12, 9, 5).toISOString();
  expect(toFields({ at })).toEqual({ day: "2026-03-12", time: "09:05" });
  expect(fromFields("2026-03-12", "09:05")).toEqual({ at });
  // The form has no seconds, and the event keeps them.
  expect(fromFields("2026-03-12", "09:05", { at: at.replace(":00.000Z", ":30.000Z") })).toEqual({
    at: at.replace(":00.000Z", ":30.000Z"),
  });
  expect(toFields({ day: "2026-03-12" })).toEqual({ day: "2026-03-12", time: "" });
  expect(fromFields("2026-03-12", "")).toEqual({ day: "2026-03-12" });
});

it("makes an address for a program, and shows its secret once", async () => {
  const address = {
    id: "x1",
    name: "Deployments",
    folder_id: top,
    owner: ada,
    state: "works",
    events: 12,
    created_at: "2026-03-12T08:00:00Z",
    last_used_at: null,
    may_replace: true,
  };
  const stopped = {
    ...address,
    id: "x2",
    name: "Old script",
    state: "person_inactive",
    owner: { id: "u2", name: "Bo" },
    may_replace: false,
  };
  const secret = "plotgres_evt_ABC";
  const { sent } = open("/events/addresses", {
    "GET /api/event-addresses": () => Response.json({ addresses: [address, stopped] }),
    "POST /api/event-addresses": () => Response.json({ address, secret }, { status: 201 }),
    "POST /api/event-addresses/x1/secret": () => Response.json({ address, secret: `${secret}2` }),
    "DELETE /api/event-addresses/x1?events=delete": () => new Response(null, { status: 204 }),
  });
  const row = async (name: string) =>
    within((await screen.findByRole("rowheader", { name: new RegExp(name) })).closest("tr") ?? document.body);
  expect(
    (await row("Old script")).getByText("Bo is deactivated. It works again if someone activates them."),
  ).toBeDefined();
  expect((await row("Deployments")).queryByText("Stopped")).toBeNull();

  press("New address");
  const folder = await screen.findByLabelText<HTMLSelectElement>("Folder");
  expect([...folder.options].map(({ value }) => value)).toEqual(["", top]);
  fill("Name", "Deployments");
  press("Create address");
  expect(await screen.findByText("Choose a folder.")).toBeDefined();
  fill("Folder", top);
  press("Create address");
  expect((await screen.findByLabelText<HTMLInputElement>("Secret")).value).toBe(secret);
  expect(sent("POST /api/event-addresses")).toEqual([{ name: "Deployments", folder_id: top }]);
  expect(screen.getByLabelText<HTMLTextAreaElement>(/^Example/).value).not.toContain(secret);
  expect(screen.getByLabelText<HTMLInputElement>("Address with the secret in it").value).toBe(
    `${location.origin}/api/incoming-events/${secret}`,
  );
  press("Done");
  expect(screen.queryByDisplayValue(secret)).toBeNull();

  press("More for Old script");
  expect(screen.getAllByRole("menuitem").map(({ textContent }) => textContent)).not.toContain("New secret");
  press("More for Old script");
  press("More for Deployments");
  press("New secret", "menuitem");
  press("Create new secret");
  expect((await screen.findByLabelText<HTMLInputElement>("Secret")).value).toBe(`${secret}2`);
  press("Done");
  press("More for Deployments");
  fireEvent.click(within(screen.getByRole("menu", { name: "Deployments" })).getByRole("menuitem", { name: "Revoke" }));
  fireEvent.click(screen.getByLabelText("Delete the 12 events that it sent too"));
  press("Revoke");
  await waitFor(() => {
    expect(sent("DELETE /api/event-addresses/x1?events=delete")).toHaveLength(1);
  });
});
