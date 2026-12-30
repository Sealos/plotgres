import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";

import { BuilderQuestion } from "../questions/BuilderQuestion";
import { SqlQuestion } from "../questions/SqlQuestion";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";

// A phone, or a window at 200 %.
vi.mock("../ui/useWide", () => ({ useWide: () => false, useVeryWide: () => false, useWidest: () => false }));

const connections = [{ id: "c1", name: "Shop", access: "sql" as const }];
const runs = "POST /api/connections/c1/run";
let server: ReturnType<typeof serve>;
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  server = serve({
    "GET /api/connections/c1/schema": () => Response.json({ loaded_at: "", schemas: [] }),
    [runs]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
  });
});

const show = (element: React.ReactNode) =>
  render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <RouterProvider router={createMemoryRouter([{ path: "*", element }])} />
      </SessionContext>
    </ToastProvider>,
  );
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const editor = () => screen.queryByRole("textbox", { name: /^SQL of/ });
const result = () => screen.queryByRole("region", { name: "Result" });

/** Opens a saved question, whose answer is there, and goes to its SQL. */
async function write(sql = "select 1 as n", parameters: Parameters<typeof testQuestion>[0] = {}) {
  show(<SqlQuestion connections={connections} question={testQuestion({ sql, ...parameters })} onCreated={vi.fn()} />);
  await screen.findByText("1 row");
  press("SQL");
  await waitFor(() => {
    expect(editor()).not.toBeNull();
  });
  expect(result()).toBeNull();
}
const explain = () => {
  press("Explain");
  fireEvent.click(screen.getByRole("menuitem", { name: /without running it/ }));
};

it("shows the plan of a query that is explained from its SQL", async () => {
  await write();
  server.routes[runs] = () =>
    ndjson([
      columnsLine(["QUERY PLAN", "json"]),
      [JSON.stringify([{ Plan: { "Node Type": "Result", "Plan Rows": 1, "Total Cost": 1 } }])],
      lastLine,
    ]);
  explain();
  await waitFor(() => {
    expect(screen.getByRole("tab", { name: "Plan", selected: true })).toBeDefined();
  });
  expect(editor()).toBeNull();
});

it("shows why a query cannot be explained", async () => {
  await write();
  server.routes[runs] = () => ndjson([{ error: { code: "query_failed", message: "no such table" } }]);
  explain();
  expect(await screen.findByRole("alert")).toBeDefined();
  expect(result()).not.toBeNull();
});

it("shows the answer to a query that is run with the keys of the editor", async () => {
  await write();
  fireEvent.keyDown(editor() ?? document.body, { key: "Enter", keyCode: 13, ctrlKey: true });
  await waitFor(() => {
    expect(result()).not.toBeNull();
  });
  // Changing back while it runs or after it is up to the person.
  press("SQL");
  expect(result()).toBeNull();
});

it("shows the answer after Enter in the field of a parameter", async () => {
  await write("select {{n}}", {
    parameters: [{ name: "n", label: "", type: "number", default_value: "1", required: false }],
  });
  const field = screen.getByLabelText(/^n/);
  const form = field.closest("form");
  if (form === null) {
    fireEvent.keyDown(field, { key: "Enter" });
  } else {
    fireEvent.submit(form);
  }
  await waitFor(() => {
    expect(result()).not.toBeNull();
  });
});

it("shows the SQL again if something in it keeps it from running", async () => {
  show(
    <SqlQuestion connections={connections} question={testQuestion({ sql: "select a_{{b}}" })} onCreated={vi.fn()} />,
  );
  await waitFor(() => {
    expect(server.sent(runs)).toHaveLength(1);
  });
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Run" })).toBeDefined();
  });
  for (let times = 0; times < 2; times++) {
    expect(editor()).toBeNull();
    press("Run");
    await waitFor(() => {
      expect(editor()).not.toBeNull();
    });
    expect(document.querySelector(".cm-problem-message")?.textContent).toContain("stands for a whole value");
    press("Result");
  }
});

it("shows the result or the chart when its key is pressed", async () => {
  await write();
  act(() => {
    (document.activeElement as HTMLElement | null)?.blur();
  });
  fireEvent.keyDown(document.body, { key: "t" });
  expect(result()).not.toBeNull();
});

it("shows the SQL of a question that is built each time it is asked for", async () => {
  const definition = {
    source: { alias: "orders", schema: "public", table: "orders" },
    columns: [{ aggregate: "count" as const }],
  };
  show(
    <BuilderQuestion
      connections={connections}
      question={testQuestion({ kind: "builder", definition })}
      onCreated={vi.fn()}
    />,
  );
  for (let times = 0; times < 2; times++) {
    fireEvent.click(await screen.findByRole("button", { name: "Change" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Show the SQL", hidden: true }));
    expect(screen.getByRole("tab", { name: "SQL", selected: true })).toBeDefined();
    expect(screen.queryByRole("button", { name: "Result" })).toBeNull();
  }
});

it("uncovers the answer of a question that is built with the keys that run it", async () => {
  show(<BuilderQuestion connections={connections} onCreated={vi.fn()} />);
  expect(await screen.findByRole("button", { name: "Result" })).toBeDefined();
  fireEvent.keyDown(screen.getByRole("button", { name: "Result" }), { key: "Enter", ctrlKey: true });
  expect(screen.getByRole("button", { name: "Change" })).toBeDefined();
});

it("says in full that the row limit was reached, and leads to it", async () => {
  server.routes["POST /api/connections/c1/builder/run"] = () =>
    ndjson([
      columnsLine(["id", "integer"]),
      ["1"],
      ["2"],
      { ...lastLine, row_count: 2, limited: true, unsorted: true },
    ]);
  const definition = {
    source: { alias: "orders", schema: "public", table: "orders" },
    columns: [{ alias: "orders", column: "id" }],
    row_limit: 2,
  };
  show(
    <BuilderQuestion
      connections={connections}
      question={testQuestion({ kind: "builder", definition })}
      onCreated={vi.fn()}
    />,
  );
  expect((await screen.findByText(/^First 2 rows/)).textContent).toBe(
    "First 2 rows Row limit reached, more rows can exist",
  );
  expect(screen.getByRole("button", { name: "Export as Excel" })).toBeDefined();
  expect(screen.getByRole("button", { name: "Export as CSV" })).toBeDefined();
  // The panel covers the answer here.
  press("Row limit reached, more rows can exist");
  await waitFor(() => {
    expect(document.activeElement).toBe(screen.getByLabelText("Row limit"));
  });
});
