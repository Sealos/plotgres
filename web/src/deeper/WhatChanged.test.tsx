import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Question } from "../api/types";
import type { BuilderDraft } from "../questions/draft";
import { tableVisualization } from "../questions/visualization";
import { routes as pages } from "../routes";
import { clearDrafts, draftNames, readDraft } from "../session/drafts";
import { fromSent } from "../builder/definition";
import { resultFromColumns } from "../results/resultSet";
import { SessionContext } from "../session/session";
import { lastLine, ndjson, sourceLine, testQuestion, testSession } from "../test/api";
import { type Handler, serve } from "../test/server";
import type { AskedQuestion } from "./steps";
import { WhatChanged } from "./WhatChanged";

const at = { alias: "orders", column: "at", time_bucket: "month" as const };
const definition = {
  source: { alias: "orders", schema: "public", table: "orders" },
  columns: [at, { aggregate: "count" as const }],
  filters: [{ alias: "orders", column: "state", operator: "equals" as const, parameter: "state" }],
};
const parameters = [{ name: "state", label: "State", type: "text" as const, default_value: "paid", required: false }];
const question: Question = testQuestion({
  kind: "builder",
  access: "explore",
  name: "Orders by month",
  parameters,
  visualization: tableVisualization,
});
delete question.sql;
const columns = {
  columns: [
    { name: "at_month", type: "date", period: "month", title: "Month of at" },
    { name: "count", type: "bigint", title: "Number of rows" },
  ],
};
const run = "POST /api/connections/c1/builder/run";
const field = (column: string) => ({ alias: "orders", column });
const compare = {
  period: 0,
  measure: 1,
  with: "2026-05-01",
  tried: 2,
  today: "2026-07-09",
  over_time: definition,
  columns: [
    { field: field("channel"), title: "channel" },
    { field: field("country"), title: "country" },
    { field: field("note"), title: "note" },
  ],
};
const answer = (...rows: (string | null)[][]) =>
  ndjson([
    {
      columns: [
        { name: "value", type: "text" },
        { name: "is_rest", type: "boolean" },
        { name: "now", type: "numeric" },
        { name: "before", type: "numeric" },
        { name: "groups", type: "bigint" },
      ],
    },
    ...rows,
    { ...lastLine, row_count: rows.length },
  ]);
const byChannel = () => answer(["web", "f", "700", "960", "1"], ["shop", "f", "408", "560", "1"]);
const byCountry = () =>
  answer(
    ["IT", "f", "640", "1020", "1"],
    ["ES", "f", "49", "100", "1"],
    [null, "f", null, "20", "1"],
    [null, "t", "419", "380", "6"],
  );
interface Sent {
  compare?: { by: { column: string }; with: string; part: object };
  behind?: object;
}
const answers: Handler = (body) => {
  const { compare: asked } = body as Sent;
  return asked === undefined
    ? ndjson([{ columns: [{ name: "id", type: "integer" }] }, ["41"], lastLine])
    : asked.by.column === "country"
      ? byCountry()
      : byChannel();
};

async function open(
  changes: { compare?: object | undefined; hasNothing?: boolean; more?: Record<string, Handler> } = {},
) {
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "explore" }] }),
    "GET /api/questions": () => Response.json({ questions: [] }),
    "GET /api/dashboards": () => Response.json({ dashboards: [] }),
    "GET /api/questions/q1": () => Response.json({ ...question, definition }),
    "GET /api/dashboards/d1": () =>
      Response.json({
        id: "d1",
        name: "Sales",
        description: "",
        refresh_seconds: null,
        version: 1,
        created_by: { id: "u1", name: "Ada" },
        folder_id: "f",
        owner: { id: "u1", name: "Ada" },
        tags: [],
        updated_at: "2026-01-31T12:00:00Z",
        filters: [],
        cards: [
          {
            id: "a",
            x: 0,
            y: 0,
            width: 6,
            height: 6,
            kind: "question",
            status: "ready",
            title: "",
            question,
            mappings: [],
          },
        ],
      }),
    "POST /api/dashboards/d1/cards/a/run": () =>
      ndjson([
        sourceLine(3),
        columns,
        ["2026-06-01", "1108"],
        ["2026-05-01", "1520"],
        ["2026-04-01", "1400"],
        { ...lastLine, row_count: 3 },
      ]),
    "POST /api/connections/c1/builder/steps": () =>
      Response.json({ steps: [], compare: "compare" in changes ? changes.compare : compare }),
    [run]: answers,
    ...changes.more,
  });
  const router = createMemoryRouter(pages, { initialEntries: ["/dashboards/d1"] });
  render(<RouterProvider router={router} />);
  const card = await screen.findByRole("region", { name: "Orders by month" });
  fireEvent.focus(await within(card).findByRole("gridcell", { name: "1108" }));
  fireEvent.click(screen.getByRole("button", { name: "Drill down" }));
  const menu = await screen.findByRole("menu", { name: /^Drill down/, hidden: true });
  if (changes.hasNothing !== true) {
    await within(menu).findByRole("menuitem", { name: "Show the rows behind it", hidden: true });
  }
  return { ...server, router, menu };
}
const start = async (changes: Parameters<typeof open>[0] = {}) => {
  const all = await open(changes);
  fireEvent.click(await within(all.menu).findByRole("menuitem", { name: "What changed?", hidden: true }));
  return { ...all, dialog: await screen.findByRole("dialog", { name: "What changed in Jun 2026?" }) };
};
const comparisons = (bodies: readonly unknown[]) =>
  (bodies as Sent[]).flatMap((body) =>
    body.compare === undefined ? [] : [`${body.compare.by.column} with ${body.compare.with}`],
  );

beforeEach(() => {
  clearDrafts();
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
});

describe("what changed between two periods", () => {
  it("is offered only if the server says that it can be compared", async () => {
    const { menu } = await open({ compare: undefined });
    expect(within(menu).queryByRole("menuitem", { name: "What changed?", hidden: true })).toBeNull();
  });

  it("is not offered for a question about who comes back, also if it is drawn as lines", async () => {
    const cohort = {
      who: { alias: "orders", column: "customer_id" },
      time: { alias: "orders", column: "at" },
      period: "month",
      periods: 12,
    };
    const lines = {
      ...tableVisualization,
      type: "line",
      x_column: "periods_later",
      group_column: "cohort",
      series: [{ column: "people", label: "", color: null }],
    };
    const { menu, sent } = await open({
      hasNothing: true,
      more: {
        "GET /api/questions/q1": () =>
          Response.json({ ...question, visualization: lines, definition: { ...definition, columns: [], cohort } }),
        "POST /api/dashboards/d1/cards/a/run": () =>
          ndjson([
            sourceLine(3),
            {
              columns: [
                { name: "cohort", type: "date", period: "month" },
                { name: "people", type: "bigint" },
              ],
            },
            ["2026-06-01", "1108"],
            { ...lastLine, row_count: 1 },
          ]),
      },
    });
    expect(
      await within(menu).findByText("This question shows retention (cohorts). There is no drill-down for that yet."),
    ).toBeDefined();
    expect(within(menu).queryByRole("menuitem", { hidden: true })).toBeNull();
    expect(sent("POST /api/connections/c1/builder/steps")).toEqual([]);
  });

  it("tries a few columns one after another, and shows the one that says the most", async () => {
    const { sent, dialog } = await start();
    expect(await within(dialog).findByText("Compared by country. The largest part is IT: −380.")).toBeDefined();
    expect(
      within(dialog)
        .getAllByRole("tab")
        .map(({ textContent }) => textContent),
    ).toEqual(["By country", "By channel"]);
    expect(within(dialog).getByText("Down by 412, from 1,520 in May 2026 to 1,108 in Jun 2026 (−27%)")).toBeDefined();
    const rows = within(within(dialog).getByRole("table", { name: "Change by country" }))
      .getAllByRole("row")
      .map((row) => [...row.querySelectorAll("th, td:not([aria-hidden])")].map(({ textContent }) => textContent));
    expect(rows).toEqual([
      ["Country", "May 2026", "Jun 2026", "Change"],
      ["IT", "1,020", "640", "−380 down"],
      ["ES", "100", "49", "−51 down"],
      ["no country", "20", "nothing", "−20 down"],
      ["6 others", "380", "419", "+39 up"],
      ["Total", "1,520", "1,108", "−412 down"],
    ]);
    expect(comparisons(sent(run))).toEqual(["channel with 2026-05-01", "country with 2026-05-01"]);
    // So the lists are those that the question reads.
    expect((sent(run) as { starts_from?: string }[]).map((body) => body.starts_from)).toEqual(["q1", "q1"]);
    // The values of the dashboard and the question count for both.
    expect(sent(run)[0]).toMatchObject({
      definition: { filters: [{ parameter: "state" }] },
      compare: { part: { groups: [{ column: 0, values: ["2026-06-01"] }] }, measure: 1 },
    });
  });

  it("compares with another period, and by another column", async () => {
    const { sent, dialog } = await start();
    await within(dialog).findByText(/^Compared by country/);
    fireEvent.change(within(dialog).getByLabelText("Compare by"), { target: { value: "2" } });
    await within(dialog).findByText(/^Compared by note/);
    fireEvent.change(within(dialog).getByLabelText("Compare with"), { target: { value: "2026-04-01" } });
    await within(dialog).findByText(/^Down by 412, from 1,520 in Apr 2026/);
    await waitFor(() => {
      expect(comparisons(sent(run))).toEqual([
        "channel with 2026-05-01",
        "country with 2026-05-01",
        "note with 2026-05-01",
        "note with 2026-04-01",
        "country with 2026-04-01",
        "channel with 2026-04-01",
      ]);
    });
    expect(within(dialog).getByRole("tab", { selected: true }).textContent).toBe("By note");
  });

  it("has both numbers and names the group also where no column is likely to say more", async () => {
    const grouped = { ...definition, columns: [at, field("status"), { aggregate: "count" as const }] };
    const byStatus = { columns: [columns.columns[0], { name: "status", type: "text" }, columns.columns[1]] };
    const { menu, sent } = await open({
      compare: { ...compare, measure: 2, tried: 0 },
      more: {
        "GET /api/questions/q1": () => Response.json({ ...question, definition: grouped }),
        "POST /api/dashboards/d1/cards/a/run": () =>
          ndjson([
            sourceLine(3),
            byStatus,
            ["2026-06-01", "returned", "1108"],
            ["2026-05-01", "returned", "1520"],
            { ...lastLine, row_count: 2 },
          ]),
        [run]: (body, headers) =>
          (body as Sent).compare?.by.column === "status"
            ? answer(["returned", "f", "210", "250", "1"])
            : answers(body, headers),
      },
    });
    fireEvent.click(await within(menu).findByRole("menuitem", { name: "What changed?", hidden: true }));
    const dialog = await screen.findByRole("dialog", { name: "What changed for returned in Jun 2026?" });
    expect(await within(dialog).findByText("Down by 40, from 250 in May 2026 to 210 in Jun 2026 (−16%)")).toBeDefined();
    expect(within(dialog).queryByRole("tab")).toBeNull();
    expect(
      within(dialog).getByText("To see where the change is, choose a column under “Compare by”, such as channel."),
    ).toBeDefined();
    expect(sent(run)[0]).toMatchObject({ compare: { by: { alias: "orders", column: "status" } } });
    expect((sent(run)[0] as { compare: { by: object } }).compare.by).not.toHaveProperty("aggregate");
    fireEvent.change(within(dialog).getByLabelText("Compare by"), { target: { value: "1" } });
    expect(await within(dialog).findByRole("table", { name: "Change by country" })).toBeDefined();
  });

  it("counts the small groups that the period has, and not all that share the series on the chart", () => {
    const groups = ["DE", "PT"];
    const result = resultFromColumns(
      [
        { name: "at", type: "date", period: "month" },
        { name: "country", type: "text" },
        { name: "count", type: "bigint" },
      ],
      [groups.map(() => "2026-06-01"), groups, groups.map(() => "1")],
    );
    const part = { result, rows: [0, 1], places: [0, 1], column: 2, label: "Jun 2026, Other (4)" };
    const asked: AskedQuestion = {
      connectionId: "c1",
      definition: fromSent({ ...definition, columns: [at, field("country"), { aggregate: "count" }] }),
      parameters: [],
      values: {},
      chart: undefined,
      columns: [],
    };
    serve({ [run]: byCountry });
    render(
      <SessionContext value={testSession()}>
        <WhatChanged
          part={part}
          asked={asked}
          groups={[
            { column: 0, values: ["2026-06-01"] },
            { column: 1, values: groups },
          ]}
          compare={{ ...compare, measure: 2, over_time: fromSent(definition) }}
          onSplit={vi.fn()}
          onClose={vi.fn()}
        />
      </SessionContext>,
    );
    expect(screen.getByRole("dialog", { name: "What changed for 2 smaller groups in Jun 2026?" })).toBeDefined();
  });

  it("starts with a column if nothing else has the numbers", async () => {
    const { dialog } = await start({ compare: { ...compare, tried: 0 } });
    expect(await within(dialog).findByRole("table", { name: "Change by channel" })).toBeDefined();
    expect(within(dialog).getByLabelText<HTMLSelectElement>("Compare by").value).toBe("0");
  });

  it("leads to the rows of a value in one of the periods, and to all periods by the column", async () => {
    const { sent, dialog, router } = await start();
    fireEvent.click(await within(dialog).findByRole("button", { name: "20: show the rows of no country, May 2026" }));
    const rows = await screen.findByRole("dialog", { name: "The rows behind no country, May 2026" });
    expect(await within(rows).findByRole("gridcell", { name: "41" })).toBeDefined();
    const last = sent(run).at(-1) as { behind: object; definition: { columns: object[] } };
    expect(last.behind).toEqual({
      groups: [
        { column: 0, values: ["2026-05-01"] },
        { column: 2, empty: true },
      ],
    });
    expect(last.definition.columns[2]).toMatchObject({ column: "country", aggregate: "" });
    fireEvent.click(within(rows).getAllByRole("button", { name: "Close" })[0] ?? rows);
    // Which ones the others are is not known here.
    expect(within(dialog).queryByRole("button", { name: /others/ })).toBeNull();
    fireEvent.click(within(dialog).getByRole("button", { name: "Show all periods by country" }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/questions/build");
    });
    const [name = ""] = draftNames("u1");
    const draft = readDraft("u1", name) as BuilderDraft;
    expect(draft.definition?.columns.map(({ column, aggregate }) => column + aggregate)).toEqual([
      "at",
      "country",
      "count",
    ]);
    expect(draft.eventsFrom).toBe("f");
    expect(draft.chart).toMatchObject({ type: "bar", x: "at_month", group: "country", series: [{ column: "count" }] });
  });

  it("compares the same days of a month that is not over, also in the rows", async () => {
    const { sent, dialog } = await start({ compare: { ...compare, today: "2026-06-17" } });
    expect(
      within(dialog).getByText(
        "Jun 2026 is not over yet. This compares the first 17 days of both, and today is not over either.",
      ),
    ).toBeDefined();
    fireEvent.click(await within(dialog).findByRole("button", { name: /^640: show the rows of IT/ }));
    await screen.findByRole("dialog", { name: "The rows behind IT, Jun 2026" });
    await waitFor(() => {
      expect(sent(run)).toHaveLength(3);
    });
    expect(sent(run)[0]).toMatchObject({ compare: { part: { first_days: 17 } } });
    expect(sent(run)[2]).toMatchObject({ behind: { first_days: 17 } });
  });

  it("says that a chart was cut at a limit", async () => {
    const { dialog } = await start({
      more: {
        "POST /api/dashboards/d1/cards/a/run": () =>
          ndjson([sourceLine(3), columns, ["2026-06-01", "1108"], { ...lastLine, row_count: 1, limited: true }]),
      },
    });
    expect(
      within(dialog).getByText("The chart was cut at a limit. This compares everything, so the numbers can differ."),
    ).toBeDefined();
  });

  it("lists the hour before once, also when the clocks change", async () => {
    const hourly = { ...definition, columns: [{ ...at, time_bucket: "hour" }, { aggregate: "count" }] };
    const hours = {
      columns: [
        { name: "at_hour", type: "timestamp with time zone", period: "hour" },
        { name: "count", type: "bigint" },
      ],
    };
    const { menu } = await open({
      compare: { ...compare, with: "2026-03-29 02:00:00+02" },
      more: {
        "GET /api/questions/q1": () => Response.json({ ...question, definition: hourly }),
        "POST /api/dashboards/d1/cards/a/run": () =>
          ndjson([
            sourceLine(3),
            hours,
            ["2026-03-29 03:00:00+02", "1108"],
            ["2026-03-29 01:00:00+01", "5"],
            { ...lastLine, row_count: 2 },
          ]),
      },
    });
    fireEvent.click(await within(menu).findByRole("menuitem", { name: "What changed?", hidden: true }));
    const select = within(await screen.findByRole("dialog", { name: /^What changed in/ })).getByLabelText(
      "Compare with",
    );
    expect(
      within(select)
        .getAllByRole("option")
        .map((option) => (option as HTMLOptionElement).value),
    ).toEqual(["2026-03-29 01:00:00+01"]);
  });

  it("says that one of two months is longer", async () => {
    const { dialog } = await start();
    expect(within(dialog).getByText("May 2026 has 1 day more than Jun 2026.")).toBeDefined();
  });

  it("keeps the column of the rows that are open, also in a browser where a press gives no focus", async () => {
    let release: (() => void) | undefined;
    const waits = new Promise<void>((resolve) => {
      release = resolve;
    });
    const file = "POST /api/connections/c1/builder/export";
    const { sent, dialog } = await start({
      more: {
        [run]: async (body, headers) => {
          if ((body as Sent).compare?.by.column === "country") {
            await waits;
          }
          return answers(body, headers);
        },
        [file]: () => new Response("id\n41\n"),
      },
    });
    const button = await within(dialog).findByRole("button", { name: "700: show the rows of web, Jun 2026" });
    fireEvent.click(button);
    const rows = await screen.findByRole("dialog", { name: "The rows behind web, Jun 2026" });
    release?.();
    // The other column says more, and would come first now.
    await waitFor(() => {
      expect(within(dialog).queryByRole("button", { name: "Stop", hidden: true })).toBeNull();
    });
    fireEvent.click(within(rows).getByRole("button", { name: "Export as CSV" }));
    await waitFor(() => {
      expect(sent(file)).toHaveLength(1);
    });
    expect((sent(file)[0] as { definition: { columns: object[] } }).definition.columns[2]).toMatchObject({
      column: "channel",
    });
    fireEvent.click(within(rows).getAllByRole("button", { name: "Close" })[0] ?? rows);
    expect(within(dialog).getByRole("tab", { selected: true }).textContent).toBe("By channel");
  });

  it("stops, and goes on with the column that somebody chooses", async () => {
    // The connection stays open until the browser closes it, which nothing does here by itself.
    let connection: ReadableStreamDefaultController | undefined;
    const slow = () =>
      new Response(
        new ReadableStream({
          start: (controller) => {
            connection = controller;
          },
        }),
      );
    let isSlow = true;
    const { sent, dialog } = await start({
      more: { [run]: (body, headers) => (isSlow ? slow() : answers(body, headers)) },
    });
    fireEvent.click(await within(dialog).findByRole("button", { name: "Stop" }));
    connection?.error(new DOMException("stopped", "AbortError"));
    await waitFor(() => {
      expect(within(dialog).queryByRole("button", { name: "Stop" })).toBeNull();
    });
    expect(sent(run)).toHaveLength(1);
    isSlow = false;
    fireEvent.click(within(dialog).getByRole("tab", { name: "By country" }));
    expect(await within(dialog).findByRole("table", { name: "Change by country" })).toBeDefined();
    fireEvent.click(within(dialog).getByRole("tab", { name: "By channel" }));
    fireEvent.click(await within(dialog).findByRole("button", { name: "Compare by channel" }));
    expect(await within(dialog).findByRole("table", { name: "Change by channel" })).toBeDefined();
  });

  it("waits to be asked again after a query that failed", async () => {
    const failed = ndjson([
      {
        ...lastLine,
        row_count: 0,
        error: { code: "query_failed", message: "canceling statement due to statement timeout" },
      },
    ]);
    const { sent, dialog } = await start({ more: { [run]: () => failed } });
    expect(await within(dialog).findByRole("button", { name: "Try again" })).toBeDefined();
    expect(sent(run)).toHaveLength(1);
  });
});
