import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it } from "vitest";

import type { ConnectionDetails, Question, QuestionSummary } from "../api/types";
import { topFolder } from "../app/folders";
import { routes as pages } from "../routes";
import type { Role } from "../shell/navigation";
import { columnsLine, lastLine, ndjson, testQuestion } from "../test/api";
import { type Handler, serve, signInRequired } from "../test/server";

const connection: ConnectionDetails = {
  id: "c1",
  name: "Shop",
  access: "sql",
  host: "db.internal",
  port: 5432,
  database: "shop",
  username: "reader",
  tls_mode: "require",
  ca_certificate: "",
  max_connections: 5,
  statement_timeout_seconds: 60,
  row_limit: 1000,
  byte_limit_megabytes: 50,
  time_zone: "UTC",
  default_access: "sql",
  expose_user_identity: false,
  forbid_stored_results: false,
  allow_server_programs: false,
  has_password: true,
};
const summary = ({ access, created_by, ...question }: Question): QuestionSummary => ({
  ...question,
  access,
  created_by,
  visualization_type: "table",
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
  const signedIn =
    (answer: () => unknown): Handler =>
    () =>
      state.signedIn ? Response.json(answer()) : signInRequired();
  const missing = () => Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 });
  const server = serve({
    "GET /api/setup": () => Response.json({ needed: false }),
    "GET /api/account": signedIn(() => ({ id: "u1", name: "Ada", email: "ada@example.com", role: state.role })),
    "GET /api/connections": signedIn(() => ({ connections: [connectionFor()] })),
    "GET /api/connections/c1": signedIn(connectionFor),
    "GET /api/connections/c1/schema": signedIn(() => ({ loaded_at: "", schemas: [] })),
    "GET /api/questions": signedIn(() => ({
      questions: state.questions.map((question) => summary(questionFor(question) as Question)),
    })),
    "GET /api/questions/q1": () => {
      const [question] = state.questions;
      return question === undefined ? missing() : signedIn(() => questionFor(question))(undefined, new Headers());
    },
    "GET /api/dashboards": signedIn(() => ({ dashboards: [] })),
    "GET /api/folders": signedIn(() => ({ folders: [{ id: topFolder, name: "Team", parent_id: null }] })),
    "POST /api/connections/c1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
    "POST /api/questions/q1/run": () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]),
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  /** Coming back to this tab, until it has the effect that is expected. */
  const comeBack = (expectation: () => void) =>
    waitFor(() => {
      fireEvent.focus(window);
      expectation();
    });
  return { state, router, comeBack, ...server };
}

const keep = (name: string, sql: string) => {
  sessionStorage.setItem(
    `plotgres.draft.u1.${name}`,
    JSON.stringify({ connectionId: "c1", name: "Mine", sql, version: 3 }),
  );
};
const draft = (name: string) =>
  JSON.parse(sessionStorage.getItem(`plotgres.draft.u1.${name}`) ?? "null") as { sql: string } | null;

beforeEach(() => {
  sessionStorage.clear();
  localStorage.clear();
});

describe("when the role changes", () => {
  it("shows the settings of a connection to a new administrator", async () => {
    const { state, comeBack } = start("/connections/c1", "editor");
    await screen.findByRole("heading", { name: "Shop" });
    state.role = "administrator";
    await comeBack(() => {
      expect(screen.getByLabelText<HTMLInputElement>("Host").value).toBe("db.internal");
    });
  });

  it("lists connections without gaps for a new administrator", async () => {
    const { state, comeBack } = start("/connections", "editor");
    await screen.findByRole("link", { name: "Shop" });
    const seen = new Set<string>();
    const observer = new MutationObserver(() => {
      seen.add(document.body.textContent);
    });
    observer.observe(document.body, { childList: true, subtree: true, characterData: true });
    state.role = "administrator";
    await comeBack(() => {
      expect(screen.getByText("db.internal:5432/shop")).toBeDefined();
    });
    observer.disconnect();
    expect([...seen].filter((text) => text.includes("undefined"))).toEqual([]);
  });

  it("does not keep what only the old role may see, even if nothing else arrives", async () => {
    keep("q1", "select 2 as mine");
    const { state, comeBack, routes } = start("/questions/q1", "administrator");
    await screen.findByLabelText("Connection");
    state.role = "viewer";
    routes["GET /api/questions/q1"] = () => new Promise(() => undefined);
    await comeBack(() => {
      expect(screen.queryByLabelText("Connection")).toBeNull();
    });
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
    await waitFor(() => {
      expect(draft("new")).toBeNull();
    });
    const editor = await screen.findByRole("textbox", { name: "SQL of Mine" });
    fireEvent.keyDown(editor, { key: "Tab", ["keyCode"]: 9 });
    await screen.findByText("Not saved");

    state.role = "editor";
    let loaded = false;
    const load = routes["GET /api/questions/q1"];
    routes["GET /api/questions/q1"] = (body, headers) => {
      loaded = true;
      return load?.(body, headers) ?? Response.error();
    };
    await comeBack(() => {
      expect(loaded).toBe(true);
    });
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
  await comeBack(() => {
    expect(screen.queryByRole("dialog", { name: "Your session has ended" })).toBeNull();
  });
  expect(await screen.findByText("First steps")).toBeDefined();
});

/** Answers a route only when it is told to, in any order. */
function hold(routes: Record<string, Handler>, route: string) {
  const waiting: ((response: Response) => void)[] = [];
  routes[route] = () =>
    new Promise((resolve) => {
      waiting.push(resolve);
    });
  return {
    waiting,
    answer: (index: number, response: Response) =>
      act(async () => {
        waiting[index]?.(response);
        await new Promise((resolve) => setTimeout(resolve));
      }),
  };
}
const ada = { id: "u1", name: "Ada", email: "ada@example.com", role: "editor" };
const ended = { name: "Your session has ended" };

describe("answers about the session that arrive late", () => {
  it("do not open the page again after the session ended", async () => {
    const { routes } = start("/questions", "editor");
    await screen.findByRole("link", { name: "Orders" });
    const account = hold(routes, "GET /api/account");
    fireEvent.focus(window);
    fireEvent.focus(window);
    await waitFor(() => {
      expect(account.waiting).toHaveLength(2);
    });
    await account.answer(1, signInRequired());
    expect(screen.getByRole("dialog", ended)).toBeDefined();
    await account.answer(0, Response.json(ada));
    expect(screen.getByRole("dialog", ended)).toBeDefined();
  });

  it("do not end the session that was started since", async () => {
    const { routes, router } = start("/questions", "editor", { "POST /api/session": () => Response.json(ada) });
    await screen.findByRole("link", { name: "Orders" });
    const dashboards = hold(routes, "GET /api/dashboards");
    await router.navigate("/dashboards");
    await waitFor(() => {
      expect(dashboards.waiting).toHaveLength(1);
    });
    const old = dashboards.waiting[0];
    routes["GET /api/account"] = signInRequired;
    fireEvent.focus(window);
    const dialog = await screen.findByRole("dialog", ended);
    fireEvent.input(screen.getByLabelText("Password"), { target: { value: "made-up password" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => {
      expect(dialog.hasAttribute("open")).toBe(false);
    });
    await act(async () => {
      old?.(signInRequired());
      await new Promise((resolve) => setTimeout(resolve));
    });
    expect(screen.queryByRole("dialog", ended)).toBeNull();
  });
});

describe("another account in another tab", () => {
  const bob = { id: "u2", name: "Bob", email: "bob@example.com", role: "editor" };

  it("is found although an old request says that nobody is signed in", async () => {
    const { routes, router } = start("/questions", "editor", { "POST /api/session": () => Response.json(ada) });
    await screen.findByRole("link", { name: "Orders" });
    const dashboards = hold(routes, "GET /api/dashboards");
    await router.navigate("/dashboards");
    await waitFor(() => {
      expect(dashboards.waiting).toHaveLength(1);
    });
    const old = dashboards.waiting[0];
    routes["GET /api/account"] = signInRequired;
    fireEvent.focus(window);
    await screen.findByRole("dialog", ended);
    fireEvent.input(screen.getByLabelText("Password"), { target: { value: "made-up password" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", ended)).toBeNull();
    });

    const account = hold(routes, "GET /api/account");
    fireEvent.focus(window);
    await waitFor(() => {
      expect(account.waiting).toHaveLength(1);
    });
    await act(async () => {
      old?.(signInRequired());
      await new Promise((resolve) => setTimeout(resolve));
    });
    await account.answer(0, Response.json(bob));
    expect(await screen.findByRole("button", { name: /Bob/ })).toBeDefined();
  });

  it("gets nothing that was started before, and is shown", async () => {
    let signedIn = ada;
    const otherUser = () =>
      Response.json({ error: { code: "other_user", message: "Someone else has signed in." } }, { status: 409 });
    const created: string[] = [];
    const details = { name: "Mine", description: "", refresh_seconds: null };
    sessionStorage.setItem(
      "plotgres.draft.u1.dashboard.gone",
      JSON.stringify({
        details,
        cards: [
          {
            key: "a",
            kind: "question",
            status: "ready",
            place: { x: 0, y: 0, width: 6, height: 5 },
            question: testQuestion(),
          },
        ],
        version: 1,
      }),
    );
    const { routes } = start("/dashboards", "editor", {
      "GET /api/account": () => Response.json(signedIn),
      "POST /api/dashboards": (_, headers) => {
        // The server allows a request without the header.
        if ((headers.get("Plotgres-User-Id") ?? signedIn.id) !== signedIn.id) {
          return otherUser();
        }
        created.push(signedIn.name);
        return Response.json({ id: "d2", name: "Mine", cards: [] }, { status: 201 });
      },
    });
    const offer = await screen.findByRole("button", { name: "Save as a new dashboard" });
    const questions = hold(routes, "GET /api/library/items?limit=200&item=question%2Fq1");
    fireEvent.click(offer);
    await waitFor(() => {
      expect(questions.waiting).toHaveLength(1);
    });
    signedIn = bob;
    // Also if this tab knows it before the request goes on.
    fireEvent.focus(window);
    expect(await screen.findByRole("button", { name: /Bob/ })).toBeDefined();
    await questions.answer(0, Response.json({ items: [] }));
    expect(created).toEqual([]);
  });

  it("finds no message of the person before, also not one that arrives late", async () => {
    let signedIn = ada;
    const { routes } = start("/account", "editor", {
      "GET /api/account": () => Response.json(signedIn),
      "PATCH /api/account": () => Response.json(ada),
    });
    const save = async () => {
      fireEvent.click(await screen.findByRole("button", { name: "Save name" }));
    };
    await save();
    expect(await screen.findAllByText("Your name was saved.")).not.toHaveLength(0);
    const late = hold(routes, "PATCH /api/account");
    await waitFor(async () => {
      await save();
      expect(late.waiting).toHaveLength(1);
    });
    signedIn = bob;
    fireEvent.focus(window);
    expect(await screen.findByRole("button", { name: /Bob/ })).toBeDefined();
    expect(screen.queryAllByText("Your name was saved.")).toHaveLength(0);
    await late.answer(0, Response.json(ada));
    expect(screen.queryAllByText("Your name was saved.")).toHaveLength(0);
  });

  it("is noticed by the next request, without coming back to the tab", async () => {
    let signedIn = ada;
    const { routes, router } = start("/questions", "editor", { "GET /api/account": () => Response.json(signedIn) });
    await screen.findByRole("link", { name: "Orders" });
    signedIn = bob;
    routes["GET /api/dashboards"] = (_, headers) =>
      headers.get("Plotgres-User-Id") === "u2"
        ? Response.json({ dashboards: [] })
        : Response.json({ error: { code: "other_user", message: "Someone else has signed in." } }, { status: 409 });
    await router.navigate("/dashboards");
    expect(await screen.findByRole("button", { name: /Bob/ })).toBeDefined();
    expect(await screen.findByText("First steps")).toBeDefined();
  });
});

describe("signing out in another tab", () => {
  const signOutElsewhere = () => {
    localStorage.setItem("plotgres.sign-out", `${String(Date.now())}.5`);
  };
  const tellThisTab = () => {
    fireEvent(window, new StorageEvent("storage", { key: "plotgres.sign-out" }));
  };
  const openUnsaved = async () => {
    keep("q1", "select 2 as mine");
    const page = start("/questions/q1", "editor");
    await screen.findByText("Not saved");
    return page;
  };

  it("takes unsaved work from the screen and from the browser", async () => {
    const { state, router } = await openUnsaved();
    state.signedIn = false;
    signOutElsewhere();
    tellThisTab();
    expect(await screen.findByLabelText("Email")).toBeDefined();
    expect(screen.queryByRole("textbox", { name: /^SQL of/ })).toBeNull();
    expect(draft("q1")).toBeNull();
    expect(router.state.location.pathname).toBe("/dashboards");
  });

  it("is noticed later by a tab that slept, although someone is signed in again", async () => {
    const { comeBack } = await openUnsaved();
    signOutElsewhere();
    await comeBack(() => {
      expect(draft("q1")).toBeNull();
    });
    expect(await screen.findByText("First steps")).toBeDefined();
  });

  it("is noticed when the next request finds no session", async () => {
    const { state, router } = await openUnsaved();
    state.signedIn = false;
    signOutElsewhere();
    act(() => {
      fireEvent.focus(window);
    });
    expect(await screen.findByLabelText("Password")).toBeDefined();
    expect([draft("q1"), router.state.location.pathname]).toEqual([null, "/dashboards"]);
  });

  it("is noticed before anything can be written after coming back", async () => {
    const { routes } = await openUnsaved();
    hold(routes, "GET /api/account");
    signOutElsewhere();
    act(() => {
      fireEvent.focus(window);
    });
    expect(draft("q1")).toBeNull();
    expect(screen.queryByRole("textbox", { name: /^SQL of/ })).toBeNull();
  });

  it("does not take what is newer, if it happens while this tab opens", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { routes, comeBack } = start("/questions/q1", "editor", {
      "GET /api/account": () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    });
    signOutElsewhere();
    routes["GET /api/account"] = () => Response.json(ada); // Signed in again.
    await act(async () => {
      answer(Response.json(ada));
      await new Promise((resolve) => setTimeout(resolve));
    });
    await screen.findByRole("textbox", { name: /^SQL of/ });
    keep("new", "select 3");
    routes["GET /api/account"] = signInRequired;
    await comeBack(() => {
      expect(screen.getByRole("dialog", ended)).toBeDefined();
    });
    expect(draft("new")?.sql).toBe("select 3");
  });

  it("does not take what was written after signing in again, if the other tab tells it late", async () => {
    const { routes, comeBack } = start("/questions/q1", "editor", { "POST /api/session": () => Response.json(ada) });
    await screen.findByRole("textbox", { name: /^SQL of/ });
    const askedAt = Date.now() - 1;
    const account = routes["GET /api/account"];
    routes["GET /api/account"] = signInRequired;
    await comeBack(() => {
      expect(screen.getByRole("dialog", ended)).toBeDefined();
    });
    fireEvent.input(screen.getByLabelText("Password"), { target: { value: "made-up password" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    await waitFor(() => {
      expect(screen.queryByRole("dialog", ended)).toBeNull();
    });
    routes["GET /api/account"] = account ?? signInRequired;
    keep("new", "select 3");
    localStorage.setItem("plotgres.sign-out", `${String(askedAt)}.5`);
    act(tellThisTab);
    expect(draft("new")?.sql).toBe("select 3");
    expect(screen.getByRole("textbox", { name: /^SQL of/ })).toBeDefined();
  });

  it.each([
    ["was opened since", undefined],
    [
      "saw another person since",
      async ({ routes, comeBack }: ReturnType<typeof start>) => {
        routes["GET /api/account"] = () => Response.json({ ...ada, id: "u2", name: "Bob" });
        await comeBack(() => {
          expect(screen.getByRole("button", { name: /Bob/ })).toBeDefined();
        });
      },
    ],
    [
      "saw the session end and another one since",
      async ({ routes, comeBack }: ReturnType<typeof start>) => {
        routes["GET /api/account"] = signInRequired;
        await comeBack(() => {
          expect(screen.getByRole("dialog", ended)).toBeDefined();
        });
        routes["GET /api/account"] = () => Response.json(ada);
        await comeBack(() => {
          expect(screen.queryByRole("dialog", ended)).toBeNull();
        });
      },
    ],
  ])("told late takes nothing from a tab that %s", async (_, meanwhile) => {
    let askedAt = Date.now() - 1;
    const page = start("/questions/q1", "editor");
    await screen.findByRole("textbox", { name: /^SQL of/ });
    if (meanwhile !== undefined) {
      await new Promise((resolve) => setTimeout(resolve, 5));
      askedAt = Date.now() - 1; // While this tab already had a session.
      await meanwhile(page);
    }
    sessionStorage.setItem("plotgres.draft.any", "newer");
    localStorage.setItem("plotgres.sign-out", `${String(askedAt)}.5`);
    act(tellThisTab);
    expect(sessionStorage.getItem("plotgres.draft.any")).toBe("newer");
    // The page of another person loads anew.
    expect(await screen.findByRole("textbox", { name: /^SQL of/ })).toBeDefined();
  });

  it("is noticed by a tab that is loaded again, and only once", async () => {
    signOutElsewhere();
    keep("q1", "select 2 as mine");
    const { state, comeBack } = start("/questions/q1", "editor");
    await screen.findByRole("textbox", { name: /^SQL of/ });
    expect(draft("q1")).toBeNull();
    // What is written from now on stays when the session only expires.
    keep("new", "select 3");
    state.signedIn = false;
    await comeBack(() => {
      expect(screen.getByRole("dialog", ended)).toBeDefined();
    });
    expect(draft("new")?.sql).toBe("select 3");
  });
});

it("tells the other tabs that this one signs out", async () => {
  let received = 0;
  const { state } = start("/questions", "editor", {
    "DELETE /api/session": async () => {
      state.signedIn = false;
      received = Date.now();
      await new Promise((resolve) => setTimeout(resolve, 20));
      return new Response(null, { status: 204 });
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: /Ada/ }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));
  expect(await screen.findByLabelText("Email")).toBeDefined();
  // With the time when it was asked for, however long the answer took.
  expect(Number.parseFloat(localStorage.getItem("plotgres.sign-out") ?? "")).toBeLessThanOrEqual(received);
});

it("says so when signing out failed", async () => {
  start("/questions", "editor", {
    "DELETE /api/session": () => Response.json({ error: { code: "busy", message: "Try again." } }, { status: 503 }),
  });
  fireEvent.click(await screen.findByRole("button", { name: /Ada/ }));
  fireEvent.click(screen.getByRole("menuitem", { name: "Sign out" }));
  expect(await screen.findByText("You are still signed in. Try again.")).toBeDefined();
});

describe("a schema that is read again", () => {
  const table = {
    name: "orders",
    kind: "table",
    comment: "",
    estimated_rows: 1,
    columns: [],
    primary_key: [],
    unique_keys: [],
    foreign_keys: [],
  };
  const open = async () => {
    const page = start("/connections/c1", "editor", {
      "GET /api/connections/c1/schema": () =>
        Response.json({ loaded_at: "", types: {}, schemas: [{ name: "public", comment: "", tables: [table] }] }),
    });
    await screen.findByRole("tree");
    return page;
  };
  const refuse = (status: number) => () =>
    Response.json({ error: { code: "no", message: "It did not work." } }, { status });
  const refresh = () => {
    fireEvent.click(screen.getByRole("button", { name: "Refresh schema" }));
  };

  it.each([403, 404])("goes away with the access to it (%i)", async (status) => {
    const { routes } = await open();
    routes["POST /api/connections/c1/schema/refresh"] = refuse(status);
    refresh();
    expect(await screen.findByText("It did not work.")).toBeDefined();
    expect(screen.queryByRole("tree")).toBeNull();
  });

  it("stays after any other failure", async () => {
    const { routes } = await open();
    routes["POST /api/connections/c1/schema/refresh"] = refuse(422);
    refresh();
    expect(await screen.findByText("It did not work.")).toBeDefined();
    expect(screen.getByRole("tree")).toBeDefined();
  });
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
    expect((await screen.findByRole("group", { name: "SQL" })).textContent).toBe("select 2 as mine");
    fireEvent.click(screen.getByRole("link", offer));
    expect((await screen.findByRole("textbox", { name: "SQL of Mine" })).textContent).toBe("select 2 as mine");
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    fireEvent.click(await screen.findByRole("button", { name: "Save question" }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/questions/q2");
    });
    expect(sent("POST /api/questions")).toMatchObject([{ sql: "select 2 as mine" }]);
    expect(sent("POST /api/questions")[0]).not.toHaveProperty("version");
    // The other new question is not touched.
    expect([draft("q1"), draft("new")?.sql]).toEqual([null, "select 3 as other"]);
  });

  it("is offered in the list of questions too, and can be discarded", async () => {
    keep("q7", "select 7 as gone");
    start("/questions", "editor");
    expect((await screen.findByRole("group", { name: "SQL" })).textContent).toBe("select 7 as gone");
    fireEvent.click(screen.getByRole("button", { name: "Discard it" }));
    expect(screen.queryByRole("group", { name: "SQL" })).toBeNull();
    expect(draft("q7")).toBeNull();
  });

  it("can be copied by someone who may not write SQL any more", async () => {
    keep("q1", "select 2 as mine");
    keep("new", "select 3 as other");
    const { router } = start("/questions/q1", "viewer");
    expect((await screen.findByRole("group", { name: "SQL" })).textContent).toBe("select 2 as mine");
    expect(await screen.findByText(/^1 row in/)).toBeDefined();
    expect(screen.queryByRole("link", offer)).toBeNull();
    await router.navigate("/questions/new");
    await waitFor(() => {
      expect(screen.getByRole("group", { name: "SQL" }).textContent).toBe("select 3 as other");
    });
  });

  it("stays when this person deletes the question, for when it comes back from the archive", async () => {
    keep("q1", "select 2 as mine");
    const { state } = start("/questions", "editor", {
      "DELETE /api/questions/q1": () => {
        state.questions = [];
        return new Response(null, { status: 204 });
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "Actions for Orders" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    fireEvent.click(await screen.findByRole("button", { name: "Delete question" }));
    expect(await screen.findByText("No questions yet")).toBeDefined();
    expect(draft("q1")?.sql).toBe("select 2 as mine");
    expect(await screen.findByText(/If it is in the archive, restore it to continue/)).toBeDefined();
  });
});

describe("the first page", () => {
  const account = "GET /api/account";
  const ada = () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" });
  const open = (path: string, routes: Record<string, Handler>) => {
    const server = serve({ "GET /api/setup": () => Response.json({ needed: false }), ...routes });
    return { ...server, router: createMemoryRouter(pages, { initialEntries: [path] }) };
  };

  // The first address leads to another page, for which the router begins again.
  it.each([
    ["/", "Dashboards"],
    ["/account", "Your account"],
  ])("asks at %s who is signed in while its code still loads, and only once", async (path, title) => {
    const { sent, router } = open(path, { [account]: ada });
    // Nothing is on the screen yet, and SessionGate comes only with it.
    expect(sent(account)).toHaveLength(1);
    render(<RouterProvider router={router} />);
    expect(await screen.findByRole("heading", { name: title })).toBeDefined();
    expect(sent(account)).toHaveLength(1);
  });

  it("does not use an answer about a session that ended in another tab since", async () => {
    const { sent, routes, router } = open("/dashboards", { [account]: ada });
    expect(sent(account)).toHaveLength(1);
    routes[account] = signInRequired;
    localStorage.setItem("plotgres.sign-out", `${String(Date.now())}.5`);
    render(<RouterProvider router={router} />);
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeDefined();
    expect(sent(account)).toHaveLength(2);
  });

  it("can ask again if the server did not answer", async () => {
    const { routes, router } = open("/dashboards", {
      [account]: () => Promise.reject(new TypeError("Failed to fetch")),
    });
    render(<RouterProvider router={router} />);
    const again = await screen.findByRole("button", { name: "Try again" });
    routes[account] = signInRequired;
    fireEvent.click(again);
    expect(await screen.findByRole("heading", { name: "Sign in" })).toBeDefined();
  });

  it("asks for nobody where no session is needed", async () => {
    const { sent, router } = open("/forgot-password", { [account]: ada });
    render(<RouterProvider router={router} />);
    await screen.findByRole("heading");
    expect(sent(account)).toHaveLength(0);
  });
});
