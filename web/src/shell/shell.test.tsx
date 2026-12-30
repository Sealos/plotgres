import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DashboardSummary, QuestionSummary } from "../api/types";
import { routes } from "../routes";
import { testQuestion } from "../test/api";
import { setSingleKeys } from "./shortcuts";

const person = { id: "u1", name: "Ada", email: "ada@example.com", role: "administrator" };
const author = { id: "u1", name: "Ada" };
const dashboard = (id: string, name: string): DashboardSummary => ({
  id,
  name,
  description: "",
  created_by: author,
  folder_id: "00000000-0000-4000-8000-000000000001",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
  refresh_seconds: null,
  version: 1,
});
const question = (id: string, name: string, changes: Partial<QuestionSummary> = {}): QuestionSummary => ({
  id,
  name,
  description: "",
  connection: { id: "c1", name: "Shop" },
  access: "sql",
  kind: "sql",
  visualization_type: "table",
  created_by: author,
  folder_id: "00000000-0000-4000-8000-000000000001",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
  ...changes,
});
const dashboards = [dashboard("d1", "Sales"), dashboard("d2", "Stock"), dashboard("d3", "Team")];
const questions = [
  question("q1", "Orders"),
  question("q2", "Revenue", { visualization_type: "bar", description: "Without tax" }),
  question("q3", "Visits"),
];

let answers: Record<string, unknown>;
beforeEach(() => {
  localStorage.clear();
  // The window of these tests is as narrow as a tablet, which begins without it.
  localStorage.setItem("plotgres.side", "shown");
  sessionStorage.clear();
  const whole = (item: DashboardSummary) => ({ ...item, filters: [], cards: [] });
  answers = {
    "/api/account": person,
    "/api/connections": { connections: [{ id: "c1", name: "Shop", access: "sql" }] },
    "/api/dashboards": { dashboards },
    "/api/questions": { questions },
    ...Object.fromEntries(dashboards.map((item) => [`/api/dashboards/${item.id}`, whole(item)])),
    "/api/questions/q1": testQuestion({ id: "q1", name: "Orders", sql: "select count(*) from orders -- all" }),
    "/api/questions/q2": testQuestion({ id: "q2", name: "Revenue", sql: "select 2" }),
  };
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string) =>
      Promise.resolve(
        path in answers
          ? Response.json(answers[path])
          : Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 }),
      ),
    ),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  const go = (to: string) => act(() => router.navigate(to));
  return { router, go, path: () => router.state.location.pathname };
}
const key = (name: string, changes: object = {}) => {
  fireEvent.keyDown(document.body, { key: name, ...changes });
};
const tabs = () =>
  within(screen.getByRole("navigation", { name: "Open" }))
    .getAllByRole("link")
    .map(({ textContent }) => textContent);
const title = (name: string) => screen.findByRole("heading", { level: 1, name });

describe("the line of tabs", () => {
  it("has what was opened, and closing a tab leads to the next one", async () => {
    const { go, path } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await go("/dashboards/d3");
    await title("Team");
    expect(tabs()).toEqual(["Sales", "Stock", "Team"]);
    await go("/dashboards/d2");
    fireEvent.click(screen.getByRole("button", { name: "Close Stock" }));
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d3");
    });
    key("w");
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d1");
    });
    key("w");
    await waitFor(() => {
      expect(path()).toBe("/dashboards");
    });
    expect(tabs()).toEqual(["Dashboards"]);
  });

  it("comes back after a reload, without what this person may not see any more", async () => {
    const { go } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    cleanup();
    answers["/api/dashboards"] = { dashboards: dashboards.slice(1) };
    open("/users");
    await waitFor(() => {
      expect(tabs()).toEqual(["Stock", "Users"]);
    });
  });

  it("keeps the tab of a page that somebody decides not to leave", async () => {
    const { path } = open("/dashboards/d1/edit");
    fireEvent.click(await screen.findByRole("button", { name: "Name and refresh" }));
    fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Changed" } });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    fireEvent.click(screen.getByRole("button", { name: /^Close Changed/ }));
    fireEvent.click(
      within(await screen.findByRole("alertdialog", { name: "Leave without saving?" })).getByRole("button", {
        name: "Cancel",
      }),
    );
    expect(tabs()).toEqual(["Changed"]);
    expect(path()).toBe("/dashboards/d1/edit");
  });

  it("does not close it later either, when the person leaves in another way", async () => {
    const { path } = open("/dashboards/d1/edit");
    fireEvent.click(await screen.findByRole("button", { name: "Name and refresh" }));
    fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Changed" } });
    fireEvent.click(screen.getByRole("button", { name: "Apply" }));
    const dialog = () => screen.findByRole("alertdialog", { name: "Leave without saving?" });
    fireEvent.click(screen.getByRole("button", { name: /^Close Changed/ }));
    fireEvent.click(within(await dialog()).getByRole("button", { name: "Cancel" }));
    fireEvent.click(
      within(screen.getByRole("navigation", { name: "Dashboards" })).getByRole("link", { name: "Stock" }),
    );
    fireEvent.click(within(await dialog()).getByRole("button", { name: "Discard changes" }));
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d2");
    });
    expect(tabs()).toEqual(["Sales", "Stock"]);
  });

  it("closes the tab once the changes are discarded, and not again on the way back", async () => {
    const { go, router, path } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    key("w");
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d1");
    });
    expect(tabs()).toEqual(["Sales"]);
    await go("/dashboards/d2");
    await title("Stock");
    await act(() => router.navigate(-1));
    await title("Sales");
    expect(tabs()).toEqual(["Sales", "Stock"]);
  });

  it("keeps the filters of a dashboard, but does not store them", async () => {
    const { go, router } = open("/dashboards/d1?country=IT");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    key("1");
    await waitFor(() => {
      expect(router.state.location.search).toBe("?country=IT");
    });
    const kept = [sessionStorage, localStorage].flatMap((storage) =>
      Array.from({ length: storage.length }, (_, index) => storage.getItem(storage.key(index) ?? "")),
    );
    expect(kept.join(" ")).toContain("/dashboards/d1");
    expect(kept.join(" ")).not.toContain("IT");
  });

  it("gives the focus to the next tab when one that is not open is closed", async () => {
    const { go } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    const close = screen.getByRole("button", { name: "Close Sales" });
    close.focus();
    fireEvent.click(close);
    expect(tabs()).toEqual(["Stock"]);
    expect(document.activeElement?.textContent).toBe("Stock");
  });

  it("puts all of them into a menu when there is no room, from which the others can be closed", async () => {
    vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(200);
    const { go, path } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    fireEvent.click(await screen.findByRole("button", { name: "All open tabs" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Sales" }));
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d1");
    });
    fireEvent.click(screen.getByRole("button", { name: "All open tabs" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Close the others" }));
    expect(tabs()).toEqual(["Sales"]);
    expect(screen.queryByRole("button", { name: "All open tabs" })).toBeNull();
    vi.restoreAllMocks();
  });
});

describe("the keyboard", () => {
  it("goes to pages and tabs, but not while somebody types", async () => {
    const { go, path } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    key("1");
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d1");
    });
    key("[");
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d2");
    });
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Search dashboards" }), { key: "1" });
    expect(path()).toBe("/dashboards/d2");
    key("g");
    key("u");
    await waitFor(() => {
      expect(path()).toBe("/users");
    });
    key("g");
    key("s");
    await waitFor(() => {
      expect(path()).toBe("/settings");
    });
    await waitFor(() => {
      expect(tabs().at(-1)).toBe("Settings");
    });
  });

  it("takes the brackets of keyboards that write them with AltGr", async () => {
    const { go, path } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    // As Windows reports it.
    key("[", { ctrlKey: true, altKey: true });
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d1");
    });
    key("]", { ctrlKey: true, altKey: true });
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d2");
    });
    key("[", { ctrlKey: true });
    expect(path()).toBe("/dashboards/d2");
  });

  it("leaves the keys that work alone to people who turned them off", async () => {
    const { path } = open("/dashboards/d1");
    await title("Sales");
    key("?");
    fireEvent.click(await screen.findByRole("checkbox", { name: "Keys that work alone" }));
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    key("w");
    key("g");
    key("u");
    expect(path()).toBe("/dashboards/d1");
    key("k", { ctrlKey: true });
    expect(await screen.findByRole("combobox", { name: "Go to" })).toBeDefined();
    setSingleKeys(true);
  });

  it("goes on with a word that starts after G by accident", async () => {
    const { path } = open("/dashboards/d1");
    await title("Sales");
    key("g");
    fireEvent.keyDown(screen.getByRole("textbox", { name: "Search dashboards" }), { key: "u" });
    key("u");
    expect(path()).toBe("/dashboards/d1");
  });

  it("shows what every key does", async () => {
    open("/dashboards/d1");
    await title("Sales");
    key("?");
    expect(within(await screen.findByRole("dialog", { name: "Keyboard" })).getByText("Close the tab")).toBeDefined();
  });

  it("shows the keys of all buttons while the key for commands is held", async () => {
    open("/dashboards/d1");
    await title("Sales");
    vi.useFakeTimers();
    key("Control");
    expect(document.documentElement.dataset.hints).toBeUndefined();
    vi.advanceTimersByTime(500);
    expect(document.documentElement.dataset.hints).toBe("");
    fireEvent.keyUp(document.body, { key: "Control" });
    expect(document.documentElement.dataset.hints).toBeUndefined();

    // The system can keep the release of the key to itself.
    key("Control");
    vi.advanceTimersByTime(500);
    fireEvent.pointerMove(document.body, { ctrlKey: true });
    expect(document.documentElement.dataset.hints).toBe("");
    fireEvent.pointerMove(document.body);
    expect(document.documentElement.dataset.hints).toBeUndefined();
    vi.useRealTimers();
  });
});

describe("a list that cannot be loaded", () => {
  it.each([
    ["/dashboards/d1", "/api/dashboards", "Dashboards", "Stock"],
    ["/questions/q1", "/api/questions", "Questions", "Visits"],
  ])("says so beside %s, and can be asked for again", async (at, api, list, other) => {
    const whole = answers[api];
    answers = Object.fromEntries(Object.entries(answers).filter(([path]) => path !== api));
    open(at);
    if (list === "Questions") {
      fireEvent.click(await screen.findByRole("button", { name: "Questions" }));
    }
    const side = within(await screen.findByRole("navigation", { name: list }));
    expect((await side.findByRole("alert")).textContent).toContain("could not be loaded. Nothing here.");
    answers[api] = whole;
    fireEvent.click(side.getByRole("button", { name: "Try again" }));
    expect(await side.findByRole("link", { name: other })).toBeDefined();
  });

  it("leaves no tab without a name", async () => {
    delete answers["/api/dashboards"];
    const { go } = open("/dashboards/d1");
    await title("Sales");
    await go("/dashboards/d2");
    await title("Stock");
    await waitFor(() => {
      expect(tabs()).toEqual(["Dashboard", "Stock"]);
    });
    expect(screen.getByRole("button", { name: "Close Dashboard" })).toBeDefined();
  });
});

describe("the search for everything", () => {
  const options = () =>
    screen.getAllByRole("option").map((option) => option.firstElementChild?.nextElementSibling?.textContent);

  it("starts with what was opened last, except for what is open now", async () => {
    const { go, path } = open("/dashboards/d3");
    await title("Team");
    await go("/dashboards/d2");
    await title("Stock");
    await go("/dashboards/d1");
    await title("Sales");
    key("k", { ctrlKey: true });
    const field = await screen.findByRole("combobox", { name: "Go to" });
    expect(options().slice(0, 3)).toEqual(["Stock", "Team", "Sales"]);
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() => {
      expect(path()).toBe("/dashboards/d2");
    });
  });

  it("finds dashboards, questions, pages and what can be created", async () => {
    const { path } = open("/dashboards/d1");
    await title("Sales");
    key("k", { ctrlKey: true });
    const field = await screen.findByRole("combobox", { name: "Go to" });
    const search = (value: string) => {
      fireEvent.input(field, { target: { value } });
    };
    search("reven");
    expect(options()).toEqual(["Revenue"]);
    // "Visits" has it too, but does not begin with it.
    search("s");
    expect(options().indexOf("Stock")).toBeLessThan(options().indexOf("Visits"));
    expect(options().indexOf("New SQL query")).toBeLessThan(options().indexOf("Visits"));
    search("new conn");
    expect(options()).toEqual(["New connection"]);
    // The words that these pages had before.
    search("events");
    expect(options()).toContain("Event markers");
    search("pasted lists");
    expect(options()).toEqual(["Lookup tables"]);
    search("nothing like this");
    expect(screen.getByText("Nothing matches.")).toBeDefined();
    search("activity");
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() => {
      expect(path()).toBe("/activity");
    });
  });
});

describe("the list of questions", () => {
  it("does not have a question that was just deleted, whose preview would fail, while it is loaded again", async () => {
    const { path } = open("/questions/q1");
    await title("Orders");
    fireEvent.click(await screen.findByRole("button", { name: "More for this question" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    const before = fetch;
    // The new list needs longer than everything else.
    vi.stubGlobal(
      "fetch",
      vi.fn((address: string, options?: RequestInit) =>
        options?.method === "DELETE"
          ? Promise.resolve(new Response(null, { status: 204 }))
          : address === "/api/questions"
            ? new Promise<Response>(() => undefined)
            : before(address, options),
      ),
    );
    fireEvent.click(screen.getByRole("button", { name: "Delete question" }));
    await waitFor(() => {
      expect(path()).toBe("/questions");
    });
    const table = await screen.findByRole("table", { name: "Questions" });
    expect(within(table).queryByRole("link", { name: "Orders" })).toBeNull();
  });

  it("has what was opened last at the top", async () => {
    localStorage.setItem("plotgres.recent.u1", "questions/q3 dashboards/d1 questions/gone");
    open("/questions");
    const table = await screen.findByRole("table", { name: "Questions" });
    // The kind of chart is only an icon where there is no column for it, so screen readers have it with the name.
    expect(
      within(table)
        .getAllByRole("rowheader")
        .map(({ textContent }) => textContent),
    ).toEqual(["Opened last", "Visits, Table", "Others", "Orders, Table", "Revenue, Bar chartWithout tax"]);
  });

  it("asks an administrator for a database first, if there is none", async () => {
    answers["/api/connections"] = { connections: [] };
    answers["/api/questions"] = { questions: [] };
    open("/questions");
    expect((await screen.findByRole("link", { name: "Connect a database" })).getAttribute("href")).toBe(
      "/connections/new",
    );
  });

  it("names every filter in use, and each can be removed", async () => {
    const { router } = open("/questions?type=bar&connection=c1&author=u1");
    const inUse = await screen.findByRole("list", { name: "Filters in use" });
    await waitFor(() => {
      expect(
        within(inUse)
          .getAllByRole("link")
          .map(({ textContent }) => textContent),
      ).toEqual(["Bar chart", "Shop", "Ada"]);
    });
    fireEvent.click(within(inUse).getByRole("link", { name: "Remove the filter Shop" }));
    expect(router.state.location.search).toBe("?type=bar&author=u1");
  });

  it("is narrowed by a kind of chart, and by a search", async () => {
    open("/questions?type=table");
    const table = await screen.findByRole("table", { name: "Questions" });
    const names = () =>
      within(table)
        .getAllByRole("link")
        .map(({ textContent }) => textContent);
    expect(names()).toEqual(["Orders", "Visits"]);
    fireEvent.input(screen.getByRole("searchbox", { name: "Search questions" }), { target: { value: "vis" } });
    expect(names()).toEqual(["Visits"]);
  });
});

it("has the title and the buttons of the page in its main part, where the link at the top leads", async () => {
  open("/dashboards/d1");
  await title("Sales");
  const main = within(screen.getByRole("main"));
  expect(main.getByRole("heading", { level: 1, name: "Sales" })).toBeDefined();
  expect(main.getByRole("link", { name: "Edit" })).toBeDefined();
  const target = document.querySelector(
    screen.getByRole("link", { name: "Skip to content" }).getAttribute("href") ?? "",
  );
  expect(target?.contains(main.getByRole("heading", { level: 1 }))).toBe(true);
});
