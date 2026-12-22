import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { Question } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { SqlQuestion } from "./SqlQuestion";

type Handler = (body: unknown) => Response | Promise<Response>;

/** Every request in order, and what answers it by method and path. */
const requests: { route: string; body: unknown }[] = [];
let routes: Record<string, Handler>;
const sent = (route: string) => requests.filter((request) => request.route === route).map(({ body }) => body);

const draftKey = "plotgres.draft.u1.";
const connections = [{ id: "c1", name: "Shop", access: "sql" as const }, { id: "c2", name: "Support", access: "sql" as const }];
const conflict = () => Response.json({ error: { code: "version_conflict", message: "Someone else changed it." } }, { status: 409 });

beforeEach(() => {
  requests.length = 0;
  sessionStorage.clear();
  routes = {
    "GET /api/connections/c1/schema": () => Response.json({ loaded_at: "", schemas: [] }),
    "POST /api/connections/c1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
  };
  vi.stubGlobal("fetch", vi.fn((path: string, { method = "GET", body }: RequestInit = {}) => {
    const route = `${method} ${path}`;
    const parsed: unknown = typeof body === "string" ? JSON.parse(body) : undefined;
    requests.push({ route, body: parsed });
    return Promise.resolve(routes[route]?.(parsed) ?? Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 }));
  }));
});
afterEach(() => { vi.unstubAllGlobals(); });

function open(question?: Question) {
  const onCreated = vi.fn();
  const element = <SqlQuestion connections={connections} {...(question === undefined ? {} : { question })} onCreated={onCreated} />;
  const router = createMemoryRouter([{ path: "*", element }], { initialEntries: ["/questions/x"] });
  const page = render(
    <ToastProvider>
      <SessionContext value={testSession()}><RouterProvider router={router} /></SessionContext>
    </ToastProvider>,
  );
  return { onCreated, router, ...page };
}

const press = (name: string | RegExp) => { fireEvent.click(screen.getByRole("button", { name })); };
/** Changes something that is saved, without the editor, which needs a real browser to type in. */
const changeConnection = () => { fireEvent.change(screen.getByLabelText("Connection"), { target: { value: "c2" } }); };

it("runs a saved question at once, and unsaved changes only on request", async () => {
  const { unmount } = open(testQuestion());
  await waitFor(() => { expect(sent("POST /api/connections/c1/run")).toEqual([{ sql: "select 1 as n", parameters: [], values: {} }]); });
  changeConnection();
  expect(await screen.findByText("Not saved")).toBeDefined();
  unmount();

  requests.length = 0;
  open(testQuestion());
  expect(await screen.findByText("Your unsaved changes are back.", { selector: "div:not(.visually-hidden) > p" })).toBeDefined();
  expect((screen.getByLabelText<HTMLSelectElement>("Connection")).value).toBe("c2");
  expect(requests.filter(({ route }) => route.endsWith("/run"))).toEqual([]);
});

it("asks for a name before it saves a new question, and keeps the screen", async () => {
  sessionStorage.setItem(`${draftKey}new`, JSON.stringify({ sql: "select 2" }));
  const saved = testQuestion({ id: "q9", name: "Two", sql: "select 2", version: 1 });
  routes["POST /api/questions"] = () => Response.json(saved, { status: 201 });
  const { onCreated, router } = open();
  press("Save");
  press("Save question");
  expect(await screen.findByText(/Give the question a name/)).toBeDefined();
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: " Two " } });
  await act(async () => { press("Save question"); await Promise.resolve(); });
  await waitFor(() => { expect(router.state.location.pathname).toBe("/questions/q9"); });
  expect(sent("POST /api/questions")).toMatchObject([{ connection_id: "c1", name: "Two", sql: "select 2", kind: "sql", visualization: { type: "table" } }]);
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
    return input.version === version ? Response.json(testQuestion({ version: version + 1, connection: { id: "c2", name: "Support" } })) : conflict();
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
  await waitFor(() => { expect(screen.queryByText("Not saved")).toBeNull(); });
  expect(sent("PUT /api/questions/q1")).toMatchObject([{ version: 3 }, { version: 3 }, { version: 4, connection_id: "c2" }]);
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
  await waitFor(() => { expect(sent("POST /api/connections/c1/run")).toHaveLength(3); });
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
  routes["GET /api/questions/q1"] = () => Response.json(testQuestion({ sql: "select {{most}} as n", parameters, version: 4 }));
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
