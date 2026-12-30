import { EditorView } from "@codemirror/view";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { Question } from "../api/types";
import { topFolder } from "../app/folders";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { SqlQuestion } from "./SqlQuestion";
import { tableVisualization } from "./visualization";

type Handler = (body: unknown) => Response | Promise<Response>;

/** Every request in order, and what answers it by method and path. */
const requests: { route: string; body: unknown }[] = [];
let routes: Record<string, Handler>;
const sent = (route: string) => requests.filter((request) => request.route === route).map(({ body }) => body);

const draftKey = "plotgres.draft.u1.";
const connections = [
  { id: "c1", name: "Shop", access: "sql" as const },
  { id: "c2", name: "Support", access: "sql" as const },
];
const conflict = () =>
  Response.json({ error: { code: "version_conflict", message: "Someone else changed it." } }, { status: 409 });

beforeEach(() => {
  requests.length = 0;
  sessionStorage.clear();
  routes = {
    "GET /api/connections/c1/schema": () => Response.json({ loaded_at: "", schemas: [] }),
    "GET /api/connections/c1/public-tables": () => Response.json({ tables: [], places: [] }),
    "POST /api/connections/c1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
    "GET /api/folders": () => Response.json({ folders: [{ id: topFolder, name: "Team", parent_id: null }] }),
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, { method = "GET", body }: RequestInit = {}) => {
      const route = `${method} ${path}`;
      const parsed: unknown = typeof body === "string" ? JSON.parse(body) : undefined;
      requests.push({ route, body: parsed });
      return Promise.resolve(
        routes[route]?.(parsed) ??
          Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 }),
      );
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
});

function open(question?: Question, address = "/questions/x") {
  const onCreated = vi.fn();
  const element = (
    <SqlQuestion connections={connections} {...(question === undefined ? {} : { question })} onCreated={onCreated} />
  );
  const router = createMemoryRouter([{ path: "*", element }], { initialEntries: [address] });
  const page = render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <RouterProvider router={router} />
      </SessionContext>
    </ToastProvider>,
  );
  return { onCreated, router, ...page };
}

const press = (name: string | RegExp) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
/** Changes something that is saved, without the editor, which needs a real browser to type in. */
const changeConnection = () => {
  fireEvent.change(screen.getByLabelText("Connection"), { target: { value: "c2" } });
};

it("offers the values of a column, and runs while a list is not complete", async () => {
  routes["GET /api/connections/c1/schema"] = () =>
    Response.json({
      loaded_at: "",
      schemas: [
        {
          name: "public",
          tables: [
            {
              name: "places",
              kind: "table",
              columns: [
                { name: "city", position: 1, type: "text", type_oid: 25 },
                { name: "country", position: 2, type: "text", type_oid: 25 },
              ],
            },
          ],
        },
      ],
    });
  routes["GET /api/connections"] = () => Response.json({ connections });
  routes["POST /api/choices"] = () =>
    Response.json({ choices: [{ value: "Rome", label: "Rome" }], selected: [], more: false });
  const parameter = (name: string) => ({
    name,
    label: "",
    type: "text" as const,
    default_value: null,
    required: false,
  });
  open(testQuestion({ sql: "select {{city}}, {{country}}", parameters: [parameter("city"), parameter("country")] }));
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toHaveLength(1);
  });
  press("Parameters");
  const list = within(await screen.findByRole("group", { name: "List of city" }));
  fireEvent.change(list.getByLabelText("Choose from"), { target: { value: "column" } });
  press("Run");
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toHaveLength(2);
  });
  expect(JSON.stringify(sent("POST /api/connections/c1/run")[1])).not.toContain("choices");
  fireEvent.click(list.getByRole("button", { name: "Choose a table" }));
  fireEvent.click(await screen.findByRole("option", { name: "places" }));
  fireEvent.change(list.getByLabelText("Column with the value"), { target: { value: "city" } });
  fireEvent.change(list.getByLabelText("Narrowed by country"), { target: { value: "country" } });
  press("Done");
  fireEvent.click(screen.getByRole("button", { name: "city: No value" }));
  fireEvent.click(await screen.findByRole("option", { name: "Rome" }));
  expect(sent("POST /api/choices")[0]).toMatchObject({
    parameter: "city",
    parameters: [
      {
        name: "city",
        choices: {
          from: "column",
          connection_id: "c1",
          schema: "public",
          table: "places",
          value_column: "city",
          depends_on: [{ on: "country", target: "country" }],
        },
      },
      { name: "country" },
    ],
  });
  expect(screen.getByRole("button", { name: "city: Rome" })).toBeDefined();
});

it("runs a saved question at once, and unsaved changes only on request", async () => {
  const { unmount } = open(testQuestion());
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toEqual([
      { sql: "select 1 as n", parameters: [], values: {}, question_id: "q1" },
    ]);
  });
  changeConnection();
  expect(await screen.findByText("Not saved")).toBeDefined();
  unmount();

  requests.length = 0;
  open(testQuestion());
  expect(
    await screen.findByText("Your unsaved changes are back.", { selector: "div:not(.visually-hidden) > p" }),
  ).toBeDefined();
  expect(screen.getByLabelText<HTMLSelectElement>("Connection").value).toBe("c2");
  expect(requests.filter(({ route }) => route.endsWith("/run"))).toEqual([]);
});

it("says why there are no rows if an optional parameter has no value, and how to write the condition", async () => {
  const parameters = [{ name: "since", label: "Since", type: "date" as const, default_value: null, required: false }];
  const question = testQuestion({ sql: "select n from t where day >= {{since}}", parameters });
  let rows: readonly string[][] = [];
  routes["POST /api/connections/c1/run"] = () =>
    ndjson([columnsLine(["n", "bigint"]), ...rows, { ...lastLine, row_count: rows.length }]);
  open(question);
  const said = () =>
    screen.queryByText(/^“Since” has no value, so it is NULL\. A comparison with NULL finds no rows, which can be why/);
  await waitFor(() => {
    expect(said()).not.toBeNull();
  });
  expect(screen.getByText("[[ AND your_column >= {{since}} ]]")).toBeDefined();
  // Counting nothing is the same trap.
  rows = [["0"]];
  press(/^Run/);
  await screen.findByText(/^1 row in/);
  expect(said()).not.toBeNull();
  // With another number, or a value, there is nothing to explain.
  rows = [["7"]];
  press(/^Run/);
  await waitFor(() => {
    expect(said()).toBeNull();
  });
  rows = [];
  fireEvent.change(screen.getByLabelText(/^Since/), { target: { value: "2026-01-01" } });
  press(/^Run/);
  await screen.findByText(/^0 rows in/);
  expect(said()).toBeNull();

  fireEvent.change(screen.getByLabelText(/^Since/), { target: { value: "" } });
  press(/^Run/);
  await waitFor(() => {
    expect(said()).not.toBeNull();
  });
  const runs = sent("POST /api/connections/c1/run").length;
  press("Make “Since” required");
  press(/^Run/);
  await waitFor(() => {
    expect(screen.getByLabelText(/^Since/).getAttribute("aria-invalid")).toBe("true");
  });
  expect(sent("POST /api/connections/c1/run")).toHaveLength(runs);
});

it.each(["({{c}}::text IS NULL OR city = {{c}})", "city = coalesce({{c}}, city)", "true [[ and city = {{c}} ]]"])(
  "does not blame a missing value that the query expects: %s",
  async (condition) => {
    const parameters = [{ name: "c", label: "City", type: "text" as const, default_value: null, required: false }];
    routes["POST /api/connections/c1/run"] = () =>
      ndjson([columnsLine(["n", "bigint"]), { ...lastLine, row_count: 0 }]);
    open(testQuestion({ sql: `select n from t where ${condition}`, parameters }));
    await screen.findByText(/^0 rows in/);
    expect(screen.queryByText(/has no value, so it is NULL/)).toBeNull();
  },
);

it("does not say that something is back when a built question continues as SQL", async () => {
  sessionStorage.setItem(`${draftKey}new`, JSON.stringify({ connectionId: "c1", sql: "select 2", isJustMade: true }));
  const { unmount } = open();
  expect(await screen.findByText("Not saved")).toBeDefined();
  expect(screen.queryByText("Your unsaved changes are back.")).toBeNull();
  unmount();
  // After a reload they are.
  open();
  expect(
    await screen.findByText("Your unsaved changes are back.", { selector: "div:not(.visually-hidden) > p" }),
  ).toBeDefined();
});

it("asks for a name before it saves a new question, and keeps the screen", async () => {
  sessionStorage.setItem(`${draftKey}new`, JSON.stringify({ sql: "select 2" }));
  const saved = testQuestion({ id: "q9", name: "Two", sql: "select 2", version: 1 });
  routes["POST /api/questions"] = () => Response.json(saved, { status: 201 });
  const { onCreated, router } = open();
  press("Save");
  await screen.findByLabelText("Folder");
  press("Save question");
  expect(await screen.findByText(/Give the question a name/)).toBeDefined();
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: " Two " } });
  await act(async () => {
    press("Save question");
    await Promise.resolve();
  });
  await waitFor(() => {
    expect(router.state.location.pathname).toBe("/questions/q9");
  });
  expect(sent("POST /api/questions")).toMatchObject([
    { connection_id: "c1", name: "Two", sql: "select 2", kind: "sql", visualization: { type: "table" } },
  ]);
  expect(onCreated).toHaveBeenCalledWith(saved);
  expect(screen.queryByText("Not saved")).toBeNull();
  expect(sessionStorage.length).toBe(0);
});

it("lets the person decide when someone else saved a newer version", async () => {
  const newest = testQuestion({ version: 4, sql: "select 4", connection: { id: "c1", name: "Shop" } });
  routes["GET /api/questions/q1"] = () => Response.json(newest);
  let version = 3;
  routes["PUT /api/questions/q1"] = (body) => {
    const input = body as { version: number; connection_id: string };
    return input.version === version
      ? Response.json(testQuestion({ version: version + 1, connection: { id: "c2", name: "Support" } }))
      : conflict();
  };
  version = 4;
  open(testQuestion());
  changeConnection();
  press("Save");
  expect(await screen.findByRole("alertdialog", { name: "Someone else saved a newer version" })).toBeDefined();
  // Nothing is lost while deciding.
  press("Keep editing");
  expect(screen.getByText("Not saved")).toBeDefined();

  press("Save");
  await screen.findByRole("alertdialog", { name: "Someone else saved a newer version" });
  await screen.findByText(/after you opened it/);
  press("Replace theirs with mine");
  await waitFor(() => {
    expect(screen.queryByText("Not saved")).toBeNull();
  });
  expect(sent("PUT /api/questions/q1")).toMatchObject([
    { version: 3 },
    { version: 3 },
    { version: 4, connection_id: "c2" },
  ]);
});

it("marks rows of earlier values, and starts with the defaults when it loads the newer version", async () => {
  const parameters = [{ name: "most", label: "Most", type: "integer" as const, default_value: "2", required: true }];
  const question = testQuestion({ sql: "select {{most}} as n", parameters });
  routes["GET /api/questions/q1"] = () => Response.json({ ...question, version: 4 });
  routes["PUT /api/questions/q1"] = conflict;
  open(question);
  await screen.findByText(/^1 row in/);
  fireEvent.change(screen.getByLabelText(/^Most/), { target: { value: "5" } });
  expect(screen.getByText("Rows of earlier values")).toBeDefined();
  press("Run");
  await screen.findByText(/^1 row in/);
  expect(screen.queryByText("Rows of earlier values")).toBeNull();

  changeConnection();
  press("Save");
  await screen.findByText(/after you opened it/);
  press("Discard mine and load theirs");
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toHaveLength(3);
  });
  expect(sent("POST /api/connections/c1/run")[2]).toMatchObject({ values: { most: "2" } });
  expect(screen.getByLabelText<HTMLInputElement>(/^Most/).value).toBe("");
});

it("can load the newer version instead", async () => {
  routes["GET /api/questions/q1"] = () => Response.json(testQuestion({ name: "Newer", version: 4 }));
  routes["PUT /api/questions/q1"] = conflict;
  open(testQuestion());
  changeConnection();
  press("Save");
  await screen.findByText(/after you opened it/);
  press("Discard mine and load theirs");
  expect(await screen.findByRole("heading", { name: "Newer" })).toBeDefined();
  expect(screen.queryByText("Not saved")).toBeNull();
  expect(sessionStorage.length).toBe(0);
});

it("does not keep the rows of my version when the newer one cannot run without a value", async () => {
  const parameters = [{ name: "most", label: "Most", type: "integer" as const, default_value: null, required: true }];
  routes["GET /api/questions/q1"] = () =>
    Response.json(testQuestion({ sql: "select {{most}} as n", parameters, version: 4 }));
  routes["PUT /api/questions/q1"] = conflict;
  open(testQuestion());
  await screen.findByText(/^1 row in/);
  changeConnection();
  press("Save");
  await screen.findByText(/after you opened it/);
  press("Discard mine and load theirs");
  expect(await screen.findByText("No result yet")).toBeDefined();
  expect(screen.queryByText(/^1 row in/)).toBeNull();
});

const keep = (changes: object) => {
  sessionStorage.setItem(
    `${draftKey}q1`,
    JSON.stringify({
      connectionId: "c1",
      name: "Orders",
      description: "",
      sql: "select 2 as n",
      declarations: [],
      showAs: "table",
      version: 3,
      ...changes,
    }),
  );
};
const choose = (name: string) => {
  press("More for this question");
  fireEvent.click(screen.getByRole("menuitem", { name }));
};

it("marks rows and plans of SQL that is not in the editor any more", async () => {
  keep({});
  open(testQuestion());
  press("Run");
  await screen.findByText(/^1 row in/);
  expect(screen.queryByText("Rows of an earlier query")).toBeNull();

  const plan = [
    { Plan: { "Node Type": "Result", "Startup Cost": 0, "Total Cost": 1, "Plan Rows": 1, "Plan Width": 4 } },
  ];
  routes["POST /api/connections/c1/run"] = () =>
    ndjson([columnsLine(["QUERY PLAN", "json"]), [JSON.stringify(plan)], lastLine]);
  press("Explain");
  fireEvent.click(screen.getByRole("menuitem", { name: /^Explain ?Shows/ }));
  expect(await screen.findByRole("tab", { name: "Plan" })).toBeDefined();
  expect(screen.queryByText(/of an earlier query/)).toBeNull();

  choose("Discard changes");
  expect(screen.getByText("Plan of an earlier query")).toBeDefined();
  fireEvent.click(screen.getByRole("tab", { name: "Table" }));
  expect(screen.getByText("Rows of an earlier query")).toBeDefined();
});

it("does not show the rows of one connection under another", async () => {
  open(testQuestion());
  await screen.findByText(/^1 row in/);
  routes["PUT /api/questions/q1"] = () =>
    Response.json(testQuestion({ version: 4, connection: { id: "c2", name: "Support" } }));
  changeConnection();
  expect(screen.getByText("No result yet")).toBeDefined();
  press("Save");
  await waitFor(() => {
    expect(screen.queryByText("Not saved")).toBeNull();
  });
  expect(screen.queryByText(/^1 row in/)).toBeNull();
  fireEvent.change(screen.getByLabelText("Connection"), { target: { value: "c1" } });
  expect(screen.getByText(/^1 row in/)).toBeDefined();
});

it("asks for another connection if that of a draft is gone, and sends nothing until then", async () => {
  keep({ connectionId: "gone" });
  routes["PUT /api/questions/q1"] = () => Response.json(testQuestion({ sql: "select 2 as n", version: 4 }));
  open(testQuestion());
  const select = screen.getByLabelText<HTMLSelectElement>("Connection");
  expect(select.selectedOptions[0]?.text).toBe("Choose a connection");
  press("Run");
  press("Save");
  expect((await screen.findAllByText(/Choose another connection first/)).length).toBeGreaterThan(0);
  // Its alerts, its dashboards and whether it comes from files are read, and nothing is asked or changed.
  expect(
    requests.filter(
      ({ route }) =>
        !["GET /api/questions/q1/alerts", "GET /api/questions/q1/usage", "GET /api/files/managed/question/q1"].includes(
          route,
        ),
    ),
  ).toEqual([]);
  // Also if it is the only one, or the first.
  fireEvent.change(select, { target: { value: "c1" } });
  press("Save");
  await waitFor(() => {
    expect(sent("PUT /api/questions/q1")).toMatchObject([{ connection_id: "c1", sql: "select 2 as n" }]);
  });
});

describe("while a question is saved", () => {
  let answer: (response: Response) => void;
  beforeEach(() => {
    keep({});
    routes["PUT /api/questions/q1"] = () =>
      new Promise((resolve) => {
        answer = resolve;
      });
  });
  const saved = () => Response.json(testQuestion({ sql: "select 2 as n", version: 4 }));
  const arrive = () =>
    act(async () => {
      answer(saved());
      await new Promise((resolve) => setTimeout(resolve));
    });

  it("what is changed stays", async () => {
    routes["POST /api/connections/c1/run"] = () =>
      ndjson([columnsLine(["day", "date"], ["n", "integer"]), ["2026-01-01", "1"], lastLine]);
    open(testQuestion());
    press("Run");
    await screen.findByText(/^1 row in/);
    press("Save");
    fireEvent.click(screen.getByRole("tab", { name: "Chart" }));
    fireEvent.click(await screen.findByRole("radio", { name: "Bar chart" }));
    await arrive();
    expect(screen.getByText("Not saved")).toBeDefined();
    press("Save");
    expect(sent("PUT /api/questions/q1")[1]).toMatchObject({ version: 4, visualization: { type: "bar" } });
  });

  it("it cannot be saved a second time from its dialog", async () => {
    open(testQuestion());
    for (const name of ["Cancel", "Save question"]) {
      choose("Name and description");
      press("Save question");
      press(name);
    }
    expect(sent("PUT /api/questions/q1")).toHaveLength(1);
    await arrive();
    expect(screen.queryByText("Not saved")).toBeNull();
  });

  it("a chart that is changed is still shown after saving it as a table", async () => {
    keep({ showAs: "chart", chart: { type: "line", x: "day", series: [{ column: "n" }] } });
    routes["POST /api/connections/c1/run"] = () =>
      ndjson([columnsLine(["day", "date"], ["n", "integer"]), ["2026-01-01", "1"], lastLine]);
    open(testQuestion());
    press("Run");
    await screen.findByText(/^1 row in/);
    choose("Name and description");
    fireEvent.change(screen.getByLabelText("Show it as"), { target: { value: "table" } });
    press("Save question");
    press("Cancel");
    fireEvent.click(await screen.findByRole("radio", { name: "Bar chart" }));
    await arrive();
    press("Save");
    expect(sent("PUT /api/questions/q1")).toMatchObject([
      { visualization: { type: "table" } },
      { visualization: { type: "bar" } },
    ]);
  });

  it("the person can leave, and is neither called back nor told of unsaved changes later", async () => {
    const { router, unmount } = open(testQuestion());
    press("Save");
    unmount();
    await arrive();
    expect(router.state.location.pathname).toBe("/questions/x");
    expect(sessionStorage.length).toBe(0);
  });
});

it("does not call a person back to a new question that they left while it was saved", async () => {
  sessionStorage.setItem(`${draftKey}new`, JSON.stringify({ sql: "select 2" }));
  let answer: (response: Response) => void = () => undefined;
  routes["POST /api/questions"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  const { onCreated, router, unmount } = open();
  press("Save");
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Two" } });
  press("Save question");
  unmount();
  await act(async () => {
    answer(Response.json(testQuestion({ id: "q9" }), { status: 201 }));
    await new Promise((resolve) => setTimeout(resolve));
  });
  expect(onCreated).not.toHaveBeenCalled();
  expect(router.state.location.pathname).toBe("/questions/x");
});

it("keeps the chosen connection of a new question in the address, for a reload", async () => {
  sessionStorage.setItem(`${draftKey}new`, JSON.stringify({ sql: "select 2" }));
  const { router } = open();
  changeConnection();
  await waitFor(() => {
    expect(router.state.location.search).toBe("?connection=c2");
  });
});

it("keeps what was written after a deletion was confirmed", async () => {
  keep({});
  let answer: (response: Response) => void = () => undefined;
  routes["DELETE /api/questions/q1"] = () =>
    new Promise((resolve) => {
      answer = resolve;
    });
  const { router } = open(testQuestion());
  choose("Delete");
  press("Delete question");
  press("Cancel");
  changeConnection();
  await act(async () => {
    answer(new Response(null, { status: 204 }));
    await new Promise((resolve) => setTimeout(resolve));
  });
  expect(router.state.location.pathname).toBe("/questions/x");
  expect(JSON.parse(sessionStorage.getItem(`${draftKey}q1`) ?? "null")).toMatchObject({
    sql: "select 2 as n",
    connectionId: "c2",
  });
});

describe("a chart whose columns are gone", () => {
  const chart = {
    ...tableVisualization,
    type: "line" as const,
    x_column: "day",
    series: [{ column: "n", label: "", color: null }],
  };
  const answerWith = (...columns: [string, string][]) => {
    routes["POST /api/connections/c1/run"] = () => ndjson([columnsLine(...columns), columns.map(() => "1"), lastLine]);
  };
  const isShown = (name: string) => screen.getByRole("tab", { name }).getAttribute("aria-selected");

  it("gives way to the table, and says what is missing if it is opened", async () => {
    answerWith(["total", "integer"]);
    open(testQuestion({ visualization: chart }));
    await screen.findByText(/^1 row in/);
    expect(isShown("Table")).toBe("true");
    fireEvent.click(screen.getByRole("tab", { name: "Chart" }));
    expect(await screen.findByText(/^The result has no column named "day"/)).toBeDefined();
    // Nothing was changed by that.
    expect(screen.queryByText("Not saved")).toBeNull();
  });

  it("stays if the result has them", async () => {
    answerWith(["day", "date"], ["n", "integer"], ["more", "text"]);
    open(testQuestion({ visualization: chart }));
    await screen.findByText(/^1 row in/);
    expect(isShown("Chart")).toBe("true");
  });
});

it("suggests the personal folder for a copy of something private", async () => {
  localStorage.setItem("plotgres.folder.u1", "00000000-0000-4000-8000-000000000001");
  open(testQuestion({ folder_id: "personal" }));
  press("More for this question");
  fireEvent.click(screen.getByRole("menuitem", { name: "Save as a new question" }));
  expect((await screen.findByLabelText<HTMLSelectElement>("Folder")).value).toBe("personal");
});

describe("saving into a folder", () => {
  const saveAsNew = async () => {
    fireEvent.click(screen.getByRole("button", { name: "More for this question" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Save as a new question" }));
    return screen.findByRole<HTMLButtonElement>("button", { name: "Save question" });
  };

  it("waits until the folders are loaded, and never becomes private because of that", async () => {
    let fails = true;
    const folders = routes["GET /api/folders"];
    routes["GET /api/folders"] = (body) =>
      fails || folders === undefined
        ? Response.json({ error: { code: "internal_error", message: "It broke." } }, { status: 500 })
        : folders(body);
    routes["POST /api/questions"] = () => Response.json(testQuestion({ id: "q2" }), { status: 201 });
    open(testQuestion());
    const save = await saveAsNew();
    expect(save.disabled).toBe(true);
    expect(
      await screen.findByText(/The folders could not be loaded, so nothing can be saved yet. It broke/),
    ).toBeDefined();
    fireEvent.click(save);
    fails = false;
    press("Try again");
    expect((await screen.findByLabelText<HTMLSelectElement>("Folder")).value).toBe(topFolder);
    expect(sent("POST /api/questions")).toEqual([]);
    press("Save question");
    await waitFor(() => {
      expect(sent("POST /api/questions")).toMatchObject([{ folder_id: topFolder }]);
    });
  });
});

describe("tags of a draft", () => {
  it("that got another name meanwhile are left out by the server, and the person learns it", async () => {
    sessionStorage.setItem(
      `${draftKey}q1`,
      JSON.stringify({
        connectionId: "c1",
        name: "Orders",
        sql: "select 2",
        version: 3,
        tags: ["cash", "new"],
        knownTags: ["cash"],
      }),
    );
    routes["PUT /api/questions/q1"] = () =>
      Response.json(testQuestion({ sql: "select 2", version: 4, tags: ["money", "new"] }));
    open(testQuestion({ tags: ["money"] }));
    await screen.findByText("Not saved");
    press("Save");
    expect(
      (await screen.findAllByText("Orders was saved. Without a tag that was renamed or removed in the meantime: cash."))
        .length,
    ).toBeGreaterThan(0);
    expect(sent("PUT /api/questions/q1")).toMatchObject([{ tags: ["cash", "new"], known_tags: ["cash"] }]);
    // The next change begins from the tags of now.
    changeConnection();
    press("Save");
    await waitFor(() => {
      expect(sent("PUT /api/questions/q1")).toHaveLength(2);
    });
    expect(sent("PUT /api/questions/q1")[1]).not.toHaveProperty("tags");
  });

  it("are not sent if only an administrator changed them", async () => {
    sessionStorage.setItem(
      `${draftKey}q1`,
      JSON.stringify({
        connectionId: "c1",
        name: "Orders",
        sql: "select 2",
        version: 3,
        tags: ["cash"],
        knownTags: ["cash"],
      }),
    );
    routes["PUT /api/questions/q1"] = () =>
      Response.json(testQuestion({ sql: "select 2", version: 4, tags: ["money"] }));
    open(testQuestion({ tags: ["money"] }));
    await screen.findByText("Not saved");
    press("Save");
    await waitFor(() => {
      expect(sent("PUT /api/questions/q1")).toHaveLength(1);
    });
    expect(sent("PUT /api/questions/q1")[0]).not.toHaveProperty("tags");
    await waitFor(() => {
      expect(screen.queryByText("Not saved")).toBeNull();
    });
  });
});

it("starts with the values in the address, such as those of a dashboard, and changes nothing that is saved", async () => {
  const country = { name: "country", label: "", type: "text" as const, default_value: null, required: false };
  open(testQuestion({ sql: "select 1 where {{country}} = 'IT'", parameters: [country] }), "/questions/q1?country=IT");
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toMatchObject([{ values: { country: "IT" } }]);
  });
  expect(screen.getByLabelText<HTMLInputElement>(/^country/).value).toBe("IT");
  expect(screen.queryByText("Not saved")).toBeNull();
});

it("brings nothing back of a chart from before a version was restored", async () => {
  const drawn = (type: "bar" | "pie", more: Partial<Question["visualization"]> = {}): Question["visualization"] => ({
    ...tableVisualization,
    type,
    x_column: "city",
    series: [{ column: "orders", label: "Sold", color: 3 }],
    ...more,
  });
  const goal = { label: "Target", value: 7, column: null, right_axis: false };
  const now = testQuestion({
    visualization: drawn("bar", {
      series: [
        { column: "orders", label: "Sold", color: 3 },
        { column: "costs", label: "Spent", color: 4 },
      ],
      goals: [goal],
    }),
  });
  const earlier = testQuestion({
    visualization: drawn("pie", { series: [{ column: "orders", label: "", color: null }] }),
    version: 5,
  });
  routes["POST /api/connections/c1/run"] = () =>
    ndjson([columnsLine(["city", "text"], ["orders", "integer"], ["costs", "integer"]), ["Rome", "1", "2"], lastLine]);
  routes["PUT /api/questions/q1"] = (body) => Response.json({ ...now, ...(body as object), version: 4 });
  const { connection, ...content } = earlier;
  const entry = (version: number) => ({
    version,
    saved_at: "2026-01-31T12:00:00Z",
    saved_by: null,
    saved_with_token: false,
    restored_from: null,
    content: { ...content, connection, connection_id: "c1" },
  });
  routes["GET /api/questions/q1/versions"] = () =>
    Response.json({ versions: [entry(4), entry(1)], hidden: false, next_before: null });
  routes["POST /api/questions/q1/versions/1/restore"] = (body) =>
    Response.json({
      left_out: [],
      ends: [],
      outside: [],
      ...((body as { preview?: boolean }).preview === true ? {} : earlier),
    });
  open(now);
  const choose = async (name: string) => {
    fireEvent.click(await screen.findByRole("radio", { name }));
  };
  await choose("Pie chart");
  press("Save");
  await waitFor(() => {
    expect(sent("PUT /api/questions/q1")).toHaveLength(1);
  });
  await waitFor(() => {
    expect(screen.queryByText("Not saved")).toBeNull();
  });
  press(/^More/);
  fireEvent.click(await screen.findByRole("menuitem", { name: "Version history" }));
  fireEvent.click(await screen.findByRole("button", { name: "Restore version 1" }));
  const confirm = within(screen.getByRole("alertdialog"));
  await waitFor(() => {
    expect(confirm.getByRole<HTMLButtonElement>("button", { name: "Restore" }).getAttribute("aria-disabled")).not.toBe(
      "true",
    );
  });
  await waitFor(() => {
    fireEvent.click(confirm.getByRole("button", { name: "Restore" }));
    expect(sent("POST /api/questions/q1/versions/1/restore")).toContainEqual({ version: 4 });
  });
  await choose("Bar chart");
  press("Save");
  await waitFor(() => {
    expect(sent("PUT /api/questions/q1")).toHaveLength(2);
  });
  expect(sent("PUT /api/questions/q1")[1]).toMatchObject({
    visualization: { type: "bar", goals: [], series: [{ column: "orders", label: "", color: null }] },
  });
  expect(
    (sent("PUT /api/questions/q1")[1] as { visualization: Question["visualization"] }).visualization.series,
  ).toHaveLength(1);
});

describe("the help with SQL", () => {
  const failing = () =>
    ndjson([
      columnsLine(["n", "integer"]),
      {
        ...lastLine,
        error: { code: "query_failed", message: 'invalid input: "Ada"', detail: "Ada", sqlstate: "22P02", position: 8 },
      },
    ]);

  it("is nowhere if the connection does not allow it", async () => {
    routes["POST /api/connections/c1/run"] = failing;
    open(testQuestion());
    expect(await screen.findByText("Go to the error")).toBeDefined();
    expect(screen.queryByText(/Help with|AI SQL assistant/)).toBeNull();
    expect(requests.some(({ route }) => route.includes("sql-help"))).toBe(false);
  });

  it("gets the code of an error, and never its text", async () => {
    routes["POST /api/connections/c1/run"] = failing;
    routes["POST /api/connections/c1/sql-help/preview"] = () =>
      Response.json({
        receiver: { host: "h", model: "m" },
        instructions: "",
        message: "",
        tables_sent: 1,
        tables_total: 1,
        left_out: [],
      });
    render(
      <ToastProvider>
        <SessionContext value={testSession()}>
          <RouterProvider
            router={createMemoryRouter(
              [
                {
                  path: "*",
                  element: (
                    <SqlQuestion
                      connections={[{ id: "c1", name: "Shop", access: "sql", sql_help: true }]}
                      question={testQuestion()}
                      onCreated={vi.fn()}
                    />
                  ),
                },
              ],
              { initialEntries: ["/questions/x"] },
            )}
          />
        </SessionContext>
      </ToastProvider>,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Help with this error" }));
    await waitFor(() => {
      expect(sent("POST /api/connections/c1/sql-help/preview")).toEqual([
        { kind: "correct", question: "", sql: "select 1 as n", error: { sqlstate: "22P02", position: 8 } },
      ]);
    });
    expect(await screen.findByRole("dialog", { name: "Help with this error" })).toBeDefined();
    expect(screen.getByRole("button", { name: "AI SQL assistant", hidden: true })).toBeDefined();
  });
});

it("suggests a chart by the statement that ran, and not by all of the text", async () => {
  routes["POST /api/connections/c1/run"] = () =>
    ndjson([
      columnsLine(["id", "integer"], ["total", "integer"]),
      ["1", "5"],
      ["2", "6"],
      { ...lastLine, row_count: 2 },
    ]);
  const [first, second] = ["select id, count(*) as total from a group by id;", "select id, total from b"];
  const { container } = open(testQuestion({ sql: `${first}\n${second}` }));
  await screen.findByText(/^2 rows in/);
  fireEvent.click(screen.getByRole("tab", { name: "Chart" }));
  expect(await screen.findByRole("radio", { name: "Bar chart", checked: true })).toBeDefined();
  const content = await waitFor(() => {
    const found = container.querySelector<HTMLElement>(".cm-content");
    expect(found).not.toBeNull();
    return found ?? container;
  });
  act(() => {
    EditorView.findFromDOM(content)?.dispatch({
      selection: { anchor: first.length + 1, head: first.length + 1 + second.length },
    });
  });
  fireEvent.keyDown(content, { key: "Enter", keyCode: 13, ctrlKey: true });
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/run")).toMatchObject([{}, { sql: second }]);
  });
  expect(await screen.findByRole("heading", { name: "Summarize the rows first" })).toBeDefined();
});
