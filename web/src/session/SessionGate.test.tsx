import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { ConnectionDetails, Question, QuestionSummary } from "../api/types";
import { routes as pages } from "../routes";
import type { Role } from "../shell/navigation";
import { columnsLine, lastLine, ndjson, testQuestion } from "../test/api";
import { type Handler, serve, signInRequired } from "../test/server";

const connection: ConnectionDetails = {
  id: "c1", name: "Shop", access: "sql", host: "db.internal", port: 5432, database: "shop", username: "reader",
  tls_mode: "require", ca_certificate: "", max_connections: 5, statement_timeout_seconds: 60, row_limit: 1000,
  byte_limit_megabytes: 50, time_zone: "UTC", default_access: "sql", expose_user_identity: false, has_password: true,
};
const summary = ({ access, created_by, ...question }: Question): QuestionSummary => ({
  ...question, access, created_by, visualization_type: "table",
});

/** Answers by the current role, which can change while a page is open. */
function start(path: string, role: Role, more: Record<string, Handler> = {}) {
  const state = { role, signedIn: true, questions: [testQuestion()] };
  const access = () => (state.role === "viewer" ? "view" : "sql");
  const connectionFor = () => {
    const { id, name } = connection;
    return state.role === "administrator" ? connection : { id, name, access: access() };
  };
  const questionFor = (question: Question) => {
    const { sql, ...rest } = { ...question, access: access() } as const;
    return state.role === "viewer" ? rest : { ...rest, sql };
  };
  const signedIn = (answer: () => unknown): Handler => () => (state.signedIn ? Response.json(answer()) : signInRequired());
  const missing = () => Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 });
  const server = serve({
    "GET /api/account": signedIn(() => ({ id: "u1", name: "Ada", email: "ada@example.com", role: state.role })),
    "GET /api/connections": signedIn(() => ({ connections: [connectionFor()] })),
    "GET /api/connections/c1": signedIn(connectionFor),
    "GET /api/connections/c1/schema": signedIn(() => ({ loaded_at: "", schemas: [] })),
    "GET /api/questions": signedIn(() => ({ questions: state.questions.map((question) => summary(questionFor(question) as Question)) })),
    "GET /api/questions/q1": () => {
      const [question] = state.questions;
      return question === undefined ? missing() : signedIn(() => questionFor(question))(undefined);
    },
    "GET /api/dashboards": signedIn(() => ({ dashboards: [] })),
    "POST /api/connections/c1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
    "POST /api/questions/q1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  /** Coming back to this tab, until it has the effect that is expected. */
  const comeBack = (expectation: () => void) => waitFor(() => {
    fireEvent.focus(window);
    expectation();
  });
  return { state, router, comeBack, ...server };
}

const keep = (name: string, sql: string) => {
  sessionStorage.setItem(`plotgres.draft.u1.${name}`, JSON.stringify({ connectionId: "c1", name: "Mine", sql, version: 3 }));
};
const draft = (name: string) => JSON.parse(sessionStorage.getItem(`plotgres.draft.u1.${name}`) ?? "null") as { sql: string } | null;

beforeEach(() => { sessionStorage.clear(); });

describe("when the role changes", () => {
  it("shows the settings of a connection to a new administrator", async () => {
    const { state, comeBack } = start("/connections/c1", "editor");
    await screen.findByRole("heading", { name: "Shop" });
    state.role = "administrator";
    await comeBack(() => { expect(screen.getByLabelText<HTMLInputElement>("Host").value).toBe("db.internal"); });
  });

  it("lists connections without gaps for a new administrator", async () => {
    const { state, comeBack } = start("/connections", "editor");
    await screen.findByRole("link", { name: "Shop" });
    const seen = new Set<string>();
    const observer = new MutationObserver(() => { seen.add(document.body.textContent); });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
    state.role = "administrator";
    await comeBack(() => { expect(screen.getByText("db.internal:5432/shop")).toBeDefined(); });
    observer.disconnect();
    expect([...seen].filter((text) => text.includes("undefined"))).toEqual([]);
  });

  it("does not keep what only the old role may see, even if nothing else arrives", async () => {
    keep("q1", "select 2 as mine");
    const { state, comeBack, routes } = start("/questions/q1", "administrator");
    await screen.findByLabelText("Connection");
    state.role = "viewer";
    routes["GET /api/questions/q1"] = () => new Promise(() => undefined);
    await comeBack(() => { expect(screen.queryByLabelText("Connection")).toBeNull(); });
    expect(screen.queryByRole("textbox", { name: /^SQL of/ })).toBeNull();
    expect(draft("q1")?.sql).toBe("select 2 as mine");
  });

  it("keeps unsaved SQL, also of a question that was just created", async () => {
    keep("new", "select 1 as n");
    const { state, comeBack, routes } = start("/questions/new", "administrator", {
      "POST /api/questions": () => Response.json(testQuestion({ name: "Mine" }), { status: 201 }),
    });
    await screen.findByLabelText("Connection");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save question" }));
    await waitFor(() => { expect(draft("new")).toBeNull(); });
    const editor = await screen.findByRole("textbox", { name: "SQL of Mine" });
    fireEvent.keyDown(editor, { key: "Tab", ["keyCode"]: 9 });
    await screen.findByText("Not saved");

    state.role = "editor";
    let loaded = false;
    const load = routes["GET /api/questions/q1"];
    routes["GET /api/questions/q1"] = (body) => {
      loaded = true;
      return load?.(body) ?? Response.error();
    };
    await comeBack(() => { expect(loaded).toBe(true); });
    await screen.findByText("Not saved");
    expect((await screen.findByRole("textbox", { name: /^SQL of/ })).textContent).toContain("  select 1 as n");
  });
});

it("goes on after signing in again in another tab, and loads what failed", async () => {
  const { state, router, comeBack } = start("/questions", "editor");
  await screen.findByRole("link", { name: "Orders" });
  state.signedIn = false;
  await router.navigate("/dashboards");
  await screen.findByRole("dialog", { name: "Your session has ended" });
  state.signedIn = true;
  await comeBack(() => { expect(screen.queryByRole("dialog", { name: "Your session has ended" })).toBeNull(); });
  expect(await screen.findByText("No dashboards yet")).toBeDefined();
});

describe("unsaved SQL that has no page any more", () => {
  const offer = { name: "Continue as a new question" };

  it("of a deleted question becomes a new one", async () => {
    keep("q1", "select 2 as mine");
    keep("new", "select 3 as other");
    const { state, router, sent } = start("/questions/q1", "editor", {
      "POST /api/questions": () => Response.json(testQuestion({ id: "q2", name: "Mine" }), { status: 201 }),
    });
    state.questions = [];
    expect(await screen.findByRole("heading", { name: "Not found" })).toBeDefined();
    expect(await screen.findByText("select 2 as mine")).toBeDefined();
    fireEvent.click(screen.getByRole("link", offer));
    expect((await screen.findByRole("textbox", { name: "SQL of Mine" })).textContent).toBe("select 2 as mine");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save question" }));
    await waitFor(() => { expect(router.state.location.pathname).toBe("/questions/q2"); });
    expect(sent("POST /api/questions")).toMatchObject([{ sql: "select 2 as mine" }]);
    expect(sent("POST /api/questions")[0]).not.toHaveProperty("version");
    // The other new question is not touched.
    expect([draft("q1"), draft("new")?.sql]).toEqual([null, "select 3 as other"]);
  });

  it("is offered in the list of questions too, and can be discarded", async () => {
    keep("q7", "select 7 as gone");
    start("/questions", "editor");
    expect(await screen.findByText("select 7 as gone")).toBeDefined();
    fireEvent.click(screen.getByRole("button", { name: "Discard it" }));
    expect(screen.queryByText("select 7 as gone")).toBeNull();
    expect(draft("q7")).toBeNull();
  });

  it("can be copied by someone who may not write SQL any more", async () => {
    keep("q1", "select 2 as mine");
    keep("new", "select 3 as other");
    const { router } = start("/questions/q1", "viewer");
    expect(await screen.findByText("select 2 as mine")).toBeDefined();
    expect(await screen.findByText(/^1 row in/)).toBeDefined();
    expect(screen.queryByRole("link", offer)).toBeNull();
    await router.navigate("/questions/new");
    expect(await screen.findByText("select 3 as other")).toBeDefined();
  });

  it("goes away with a question that this person deletes", async () => {
    keep("q1", "select 2 as mine");
    const { state } = start("/questions", "editor", {
      "DELETE /api/questions/q1": () => {
        state.questions = [];
        return new Response(null, { status: 204 });
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Actions for Orders" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    fireEvent.click(screen.getByRole("button", { name: "Delete question" }));
    expect(await screen.findByText("No questions yet")).toBeDefined();
    expect(draft("q1")).toBeNull();
    expect(screen.queryByText("select 2 as mine")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /^Account/ }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));
    expect(screen.queryByRole("alertdialog", { name: "Sign out without saving?" })).toBeNull();
  });
});
