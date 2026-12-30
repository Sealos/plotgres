import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Parameter, Question } from "../api/types";
import { topFolder } from "../app/folders";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { BuilderQuestion } from "./BuilderQuestion";
import { QuestionView } from "./QuestionView";
import { SqlQuestion } from "./SqlQuestion";

/* Nothing runs with a city that belongs to the country before, however it is asked for. */

const parameters: Parameter[] = [
  { name: "country", label: "Country", type: "text", default_value: null, required: false },
  {
    name: "city",
    label: "City",
    type: "text",
    default_value: null,
    required: false,
    choices: {
      from: "column",
      schema: "public",
      table: "places",
      value_column: "city",
      depends_on: [{ on: "country", target: "country" }],
    },
  },
  {
    name: "code",
    label: "Code",
    type: "integer",
    default_value: null,
    required: false,
    choices: {
      from: "values",
      values: [
        { value: "7", label: "2024" },
        { value: "8", label: "1999" },
      ],
    },
  },
];
const filter = (parameter: string, column: string) => ({
  alias: "places",
  column,
  operator: "equals" as const,
  parameter,
});
const connections = [{ id: "c1", name: "Shop", access: "sql" as const }];
const catalog = {
  loaded_at: "1",
  types: { 1: { category: "text" }, 2: { category: "number" } },
  schemas: [
    {
      name: "public",
      tables: [
        {
          name: "places",
          kind: "table",
          columns: [
            ["country", 1],
            ["city", 1],
            ["code", 2],
          ].map(([name, type_oid], index) => ({ name, type: "x", type_oid, position: index + 1 })),
        },
      ],
    },
  ],
};

interface Page {
  element: (question: Question) => React.ReactNode;
  question: Question;
  run: string;
  export: string;
  list: string;
}
const builder: Page = {
  element: (question) => <BuilderQuestion connections={connections} question={question} onCreated={vi.fn()} />,
  question: testQuestion({
    kind: "builder",
    parameters,
    definition: {
      source: { alias: "places", schema: "public", table: "places" },
      columns: [{ aggregate: "count" }],
      filters: [filter("country", "country"), filter("city", "city"), filter("code", "code")],
    },
  }),
  run: "POST /api/connections/c1/builder/run",
  export: "POST /api/connections/c1/builder/export",
  list: "POST /api/choices",
};
const pages: Record<string, Page> = {
  "the page of a question": {
    element: (question) => <QuestionView question={question} onNewer={vi.fn()} />,
    question: testQuestion({ parameters, access: "view" }),
    run: "POST /api/questions/q1/run",
    export: "POST /api/questions/q1/export",
    list: "POST /api/questions/q1/parameters/city/choices",
  },
  "the SQL editor": {
    element: (question) => <SqlQuestion connections={connections} question={question} onCreated={vi.fn()} />,
    question: testQuestion({ parameters, sql: "select {{country}}, {{city}}, {{code}}" }),
    run: "POST /api/connections/c1/run",
    export: "POST /api/connections/c1/export",
    list: "POST /api/choices",
  },
  "the builder": builder,
};

let server: ReturnType<typeof serve>;
const rows = () => ndjson([sourceLine(1), columnsLine(["n", "integer"]), ["1"], lastLine]);
const cities: Record<string, readonly string[]> = { DE: ["Bonn"], IT: ["Rome"] };
const cityList = (body: unknown) => {
  const { values, selected } = body as { values: { country?: string }; selected: readonly string[] };
  const all = values.country === undefined ? ["Bonn", "Rome"] : (cities[values.country] ?? []);
  const choice = (value: string) => ({ value, label: value });
  return Response.json({
    choices: all.map(choice),
    selected: all.filter((city) => selected.includes(city)).map(choice),
    more: false,
  });
};
beforeEach(() => {
  sessionStorage.clear();
  const operators = [{ operator: "equals", operands: "one", parameter_types: ["text", "integer"] }];
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json(catalog),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
    "GET /api/questions/q1/alerts": () =>
      Response.json({ alerts: [], refusal: null, channels: [], may_include_value: true }),
    "POST /api/connections/c1/builder/choices": () =>
      Response.json({
        joins: [],
        multiplying_joins: [],
        types: { 1: { operators, aggregates: [] }, 2: { operators, aggregates: [] } },
        json_types: {},
        rows: [{ aggregate: "count", window_functions: [] }],
      }),
    "POST /api/connections/c1/builder/compile": () =>
      Response.json({ problems: [], warnings: [], columns: ["n"], sql: "SELECT n" }),
    ...Object.fromEntries(
      Object.values(pages).flatMap((page) => [
        [page.run, rows],
        [page.export, () => new Response("n\n1\n")],
        [page.list, cityList],
      ]),
    ),
  });
  vi.stubGlobal("URL", Object.assign(URL, { createObjectURL: () => "blob:x", revokeObjectURL: () => undefined }));
});
afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const button = (name: string | RegExp) => screen.getByRole("button", { name });
/** As a mouse does it: what is pressed down closes a list before the click. */
const click = (name: string | RegExp) => {
  fireEvent.pointerDown(button(name));
  fireEvent.click(button(name));
};
const toast = (text: RegExp | string) => screen.findByText(text, { selector: "div:not(.visually-hidden) > p" });
const valuesOf = (body: unknown) => (body as { values: Record<string, string | null> }).values;

describe.each(Object.entries(pages))("%s", (_, page) => {
  const ran = () => server.sent(page.run).map(valuesOf);

  /** Rome is chosen, and ran once. */
  async function open() {
    const router = createMemoryRouter([{ path: "*", element: page.element(page.question) }], {
      initialEntries: ["/questions/q1"],
    });
    render(
      <ToastProvider>
        <SessionContext value={testSession()}>
          <RouterProvider router={router} />
        </SessionContext>
      </ToastProvider>,
    );
    await screen.findByText(/^1 row in/);
    click("City: No value");
    fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
    click(/^Run/);
    await waitFor(() => {
      expect(ran()).toHaveLength(2);
    });
    await screen.findByText(/^1 row in/);
    expect(ran()[1]).toEqual({ country: null, city: "Rome", code: null });
    return within(screen.getByRole("form", { name: "Parameters" })).getByLabelText(/^Country/);
  }
  const bonnOnly = { country: "DE", city: null, code: null };

  it("runs with the key only after what is typed took away what does not fit", async () => {
    const field = await open();
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.keyDown(field, { key: "Enter", ctrlKey: true });
    expect(ran()).toHaveLength(2);
    await waitFor(() => {
      expect(ran()).toHaveLength(3);
    });
    expect(ran()[2]).toEqual(bonnOnly);
    expect(screen.getByText(/^Taken away, because the list does not have it any more: Rome/)).toBeDefined();
  });

  it("runs and exports with the button only after a check that is under way", async () => {
    let answer: () => void = () => undefined;
    const field = await open();
    server.routes[page.list] = (body) =>
      new Promise((resolve) => {
        answer = () => {
          resolve(cityList(body));
        };
      });
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.blur(field);
    click(/^Run/);
    click("Export as CSV");
    await act(
      () =>
        new Promise((resolve) => {
          setTimeout(resolve, 20);
        }),
    );
    expect(ran()).toHaveLength(2);
    expect(server.sent(page.export)).toEqual([]);
    answer();
    await waitFor(() => {
      expect(ran()).toHaveLength(3);
    });
    await waitFor(() => {
      expect(server.sent(page.export)).toHaveLength(1);
    });
    expect([ran()[2], valuesOf(server.sent(page.export)[0])]).toEqual([bonnOnly, bonnOnly]);
  });

  it("says that a check failed, and runs only if it is asked again", async () => {
    const field = await open();
    server.routes[page.list] = () =>
      Response.json({ error: { code: "choices_failed", message: "No." } }, { status: 422 });
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.submit(field);
    expect(
      await toast(
        "Not run: it could not be checked whether City still has Rome. Choose another one, or press Run again to use it all the same.",
      ),
    ).toBeDefined();
    expect(ran()).toHaveLength(2);
    click(/^Run/);
    await waitFor(() => {
      expect(ran()).toHaveLength(3);
    });
    expect(ran()[2]).toEqual({ country: "DE", city: "Rome", code: null });
  });

  it("does not export either when a run was refused by the same check", async () => {
    let fail: () => void = () => undefined;
    const field = await open();
    server.routes[page.list] = () =>
      new Promise((resolve) => {
        fail = () => {
          resolve(Response.json({ error: { code: "choices_failed", message: "No." } }, { status: 422 }));
        };
      });
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.submit(field);
    click("Export as CSV");
    await waitFor(() => {
      expect(server.sent(page.list).length).toBeGreaterThan(0);
    });
    fail();
    expect(await toast(/^Not run: /)).toBeDefined();
    expect(await toast(/^Not exported: /)).toBeDefined();
    expect(server.sent(page.export)).toEqual([]);
    expect(ran()).toHaveLength(2);
  });

  it("does not wait for a check for ever", async () => {
    const field = await open();
    server.routes[page.list] = () => new Promise(() => undefined);
    const answers = fetch;
    vi.stubGlobal("fetch", (path: string, init?: RequestInit) =>
      Promise.race([
        answers(path, init),
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener("abort", () => {
            reject(new DOMException("It was given up.", "AbortError"));
          });
        }),
      ]),
    );
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.blur(field);
    click("Export as CSV");
    await act(() => vi.advanceTimersByTimeAsync(10_100));
    vi.useRealTimers();
    expect(
      await toast(/^Not exported: it could not be checked whether City still has Rome\..* export again/),
    ).toBeDefined();
    expect(server.sent(page.export)).toEqual([]);
  });

  it("takes the name that is typed in a list for its value, with the button as with the key", async () => {
    await open();
    click("Code: No value");
    fireEvent.change(await screen.findByRole("combobox", { name: /for Code$/ }), { target: { value: "2024" } });
    click(/^Run/);
    await waitFor(() => {
      expect(ran()).toHaveLength(3);
    });
    expect(ran()[2]).toEqual({ country: null, city: "Rome", code: "7" });
    await screen.findByText(/^1 row in/);
    click("Code: 2024");
    const search = await screen.findByRole("combobox", { name: /for Code$/ });
    fireEvent.change(search, { target: { value: "19" } });
    fireEvent.keyDown(search, { key: "Enter", ctrlKey: true });
    await waitFor(() => {
      expect(ran()).toHaveLength(4);
    });
    expect(ran()[3]).toEqual({ country: null, city: "Rome", code: "8" });
  });
});

describe("the builder", () => {
  const page = builder;
  const show = (question: Question) => {
    const router = createMemoryRouter([{ path: "*", element: page.element(question) }], {
      initialEntries: ["/questions/q1"],
    });
    render(
      <ToastProvider>
        <SessionContext value={testSession()}>
          <RouterProvider router={router} />
        </SessionContext>
      </ToastProvider>,
    );
    return screen.findByText(/^1 row in/);
  };
  const save = "PUT /api/questions/q1";

  it("saves the value of a filter that is typed in its list", async () => {
    server.routes[save] = () => Response.json({ ...page.question, version: 4 });
    const definition = {
      source: { alias: "places", schema: "public", table: "places" },
      columns: [{ aggregate: "count" as const }],
      filters: [{ alias: "places", column: "country", operator: "equals" as const, operands: ["IT"] }],
    };
    await show({ ...page.question, parameters: [], definition });
    fireEvent.click(button(/^country is IT/));
    click("Value: IT");
    server.routes[page.list] = () =>
      new Promise((resolve) => {
        setTimeout(() => {
          resolve(Response.json({ choices: [{ value: "DE", label: "DE" }], selected: [], more: false }));
        }, 10);
      });
    fireEvent.change(await screen.findByRole("combobox", { name: /for Value$/ }), { target: { value: "D" } });
    click("Save");
    await waitFor(() => {
      expect(server.sent(save)).toHaveLength(1);
    });
    expect(server.sent(save)[0]).toMatchObject({ definition: { filters: [{ operands: ["DE"] }] } });
  });

  it("does not follow a change of the question with values that are being checked", async () => {
    let answer: () => void = () => undefined;
    await show(page.question);
    click("City: No value");
    fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
    server.routes[page.list] = (body) =>
      new Promise((resolve) => {
        answer = () => {
          resolve(cityList(body));
        };
      });
    const field = screen.getByLabelText(/^Country/);
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.blur(field);
    fireEvent.click(button(/^Remove code/));
    await waitFor(() => {
      expect(server.sent("POST /api/connections/c1/builder/compile").at(-1)).toMatchObject({
        definition: { filters: [{}, {}] },
      });
    });
    await act(
      () =>
        new Promise((resolve) => {
          setTimeout(resolve, 20);
        }),
    );
    expect(server.sent(page.run)).toHaveLength(1);
    answer();
    await waitFor(() => {
      expect(server.sent(page.run)).toHaveLength(2);
    });
    expect(valuesOf(server.sent(page.run)[1])).toEqual({ country: "DE", city: null });
  });

  it("does not follow without a filter that lost its value meanwhile", async () => {
    let answer: () => void = () => undefined;
    const { definition } = page.question;
    await show({
      ...page.question,
      ...(definition === undefined
        ? {}
        : {
            definition: {
              ...definition,
              filters: [
                ...(definition.filters ?? []),
                { alias: "places", column: "code", operator: "equals" as const, operands: ["7"] },
              ],
            },
          }),
    });
    click("City: No value");
    fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
    server.routes[page.list] = (body) => {
      const { values } = body as { values: { country?: string } };
      return values.country === undefined
        ? cityList(body)
        : new Promise((resolve) => {
            answer = () => {
              resolve(cityList(body));
            };
          });
    };
    const field = screen.getByLabelText(/^Country/);
    fireEvent.change(field, { target: { value: "DE" } });
    fireEvent.blur(field);
    const compiled = () =>
      server.sent("POST /api/connections/c1/builder/compile").at(-1) as { definition: { filters: unknown[] } };
    fireEvent.click(button(/^Remove code is \(asks/));
    await waitFor(() => {
      expect(compiled().definition.filters).toHaveLength(3);
    });
    await act(
      () =>
        new Promise((resolve) => {
          setTimeout(resolve, 20);
        }),
    );
    fireEvent.click(button(/^code is 7/));
    click("Value: 7");
    fireEvent.click(await screen.findByRole("button", { name: "Clear the value" }));
    answer();
    expect(await screen.findByText(/^Taken away, because/)).toBeDefined();
    await act(
      () =>
        new Promise((resolve) => {
          setTimeout(resolve, 20);
        }),
    );
    expect(server.sent(page.run)).toHaveLength(1);
  });

  it("does not write what was typed for one filter into another one", async () => {
    let answer: () => void = () => undefined;
    const filterOn = (column: string, operand: string) => ({
      alias: "places",
      column,
      operator: "equals" as const,
      operands: [operand],
    });
    await show({
      ...page.question,
      parameters: [],
      definition: {
        source: { alias: "places", schema: "public", table: "places" },
        columns: [{ aggregate: "count" }],
        filters: [filterOn("country", "IT"), filterOn("city", "Rome")],
      },
    });
    fireEvent.click(button(/^country is IT/));
    click("Value: IT");
    server.routes[page.list] = () =>
      new Promise((resolve) => {
        answer = () => {
          resolve(Response.json({ choices: [{ value: "DE", label: "DE" }], selected: [], more: false }));
        };
      });
    fireEvent.change(await screen.findByRole("combobox", { name: /for Value$/ }), { target: { value: "D" } });
    const asked = server.sent(page.list).length;
    click(/^Run/);
    await waitFor(() => {
      expect(server.sent(page.list).length).toBeGreaterThan(asked);
    });
    fireEvent.click(button(/^Remove country is IT/));
    answer();
    await act(
      () =>
        new Promise((resolve) => {
          setTimeout(resolve, 20);
        }),
    );
    expect(button(/^city is Rome/)).toBeDefined();
    expect(screen.queryByRole("button", { name: /^country is/ })).toBeNull();
  });
});
