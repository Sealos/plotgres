import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { DashboardSummary, QuestionSummary } from "../api/types";
import { routes as pages } from "../routes";
import { testQuestion } from "../test/api";
import { serve } from "../test/server";
import { topFolder } from "./folders";
import { fit } from "./search";
import { facetsOf, isQuestion, type LibraryItem } from "./library";

/*
 * A library that is too large to load all of it. The fake server below has every item, and gives away pages of them as the
 * real one does.
 */
const ada = { id: "u1", name: "Ada" };
const sales = "11111111-0000-4000-8000-000000000000";
const folders = [
  { id: topFolder, name: "Team", parent_id: null },
  { id: sales, name: "Sales", parent_id: topFolder },
];
const filed = { description: "", created_by: ada, owner: ada, updated_at: "2026-01-31T12:00:00Z" };
const idOf = (kind: "a" | "b", n: number) => `${kind.repeat(8)}-0000-4000-8000-${String(n).padStart(12, "0")}`;
const number = (n: number) => String(n).padStart(4, "0");

let questions: QuestionSummary[];
let dashboards: DashboardSummary[];
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  questions = Array.from({ length: 1000 }, (_, n) => ({
    ...filed,
    id: idOf("a", n),
    name: `Question ${number(n)}`,
    folder_id: n % 2 === 0 ? topFolder : sales,
    tags: n === 900 ? ["rare"] : ["common"],
    favourite: n === 800,
    connection: { id: "c1", name: "Shop" },
    access: "sql",
    kind: "sql",
    visualization_type: n === 900 ? "bar" : "table",
  }));
  dashboards = Array.from({ length: 300 }, (_, n) => ({
    ...filed,
    id: idOf("b", n),
    name: `Board ${number(n)}`,
    folder_id: topFolder,
    tags: [],
    refresh_seconds: null,
    version: 1,
  }));
});

/** What the server does with the parameters of a page. */
function pageOf(address: string) {
  const query = new URLSearchParams(address.split("?")[1]);
  const { kind, folder, q, after, limit, type, order } = Object.fromEntries(query);
  const only = query.getAll("item").map((item) => item.replace(/^\w+\//, ""));
  const found = [...dashboards, ...questions].filter(
    (item) =>
      (kind === undefined || isQuestion(item) === (kind === "question")) &&
      (only.length === 0 || only.includes(item.id)) &&
      (folder === undefined || item.folder_id === folder || (query.has("inside") && folder === topFolder)) &&
      (type === undefined || (isQuestion(item) && item.visualization_type === type)) &&
      query.getAll("tag").every((tag) => item.tags.includes(tag)) &&
      (!query.has("favourite") || item.favourite === true) &&
      (q ?? "")
        .toLowerCase()
        .split(" ")
        .every((word) => `${item.name} ${item.tags.join(" ")}`.toLowerCase().includes(word)),
  );
  if (order === "fit") {
    found.sort((a, b) => fit(q ?? "", a.name) - fit(q ?? "", b.name));
  }
  const start = Number(after ?? 0);
  const end = start + Number(limit ?? 100);
  return { items: found.slice(start, end), next_after: end < found.length ? String(end) : null };
}

function open(path: string, role = "editor") {
  const server = serve({
    "GET /api/account": () => Response.json({ ...ada, email: "ada@example.com", role }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/folders": () => Response.json({ folders }),
    "GET /api/questions": () =>
      Response.json({ questions: questions.slice(0, 200), more: true, total: questions.length }),
    "GET /api/dashboards": () =>
      Response.json({ dashboards: dashboards.slice(0, 200), more: true, total: dashboards.length }),
    "GET /api/library/facets?kind=question": () => Response.json(facetsOf(questions)),
    "GET /api/library/facets?kind=dashboard": () => Response.json(facetsOf(dashboards)),
    "GET /api/library/facets": () => Response.json(facetsOf([...questions, ...dashboards] satisfies LibraryItem[])),
    "GET /api/questions/q1": () => Response.json(testQuestion()),
    "POST /api/library/favourite": () => new Response(null, { status: 204 }),
  });
  const asked: string[] = [];
  let fails = false;
  const known = globalThis.fetch;
  globalThis.fetch = (path, options) => {
    if (typeof path === "string" && path.startsWith("/api/library/items?")) {
      asked.push(path);
      return Promise.resolve(
        fails
          ? Response.json({ error: { code: "internal_error", message: "Something went wrong." } }, { status: 500 })
          : Response.json(pageOf(path)),
      );
    }
    return known(path, options);
  };
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return {
    ...server,
    router,
    asked,
    fail: (now: boolean) => {
      fails = now;
    },
  };
}
const names = (of: HTMLElement) =>
  within(of)
    .getAllByRole("rowheader")
    .flatMap((row) =>
      within(row)
        .queryAllByRole("link")
        .map(({ textContent }) => textContent),
    );
const type = (field: HTMLElement, value: string) => {
  fireEvent.change(field, { target: { value } });
};

describe("a large library", () => {
  it("is listed in pages, of which only what can be seen is drawn", async () => {
    const { asked } = open("/questions");
    const table = await screen.findByRole("table", { name: "Questions" });
    expect(names(table)[0]).toBe("Question 0000");
    expect(names(table).length).toBeLessThan(100);
    // jsdom has no layout, so nothing tells that the end of the list comes close.
    const more = await screen.findByRole("button", { name: "Load more" });
    expect(asked.every((path) => !path.includes("after="))).toBe(true);
    fireEvent.click(more);
    await waitFor(() => {
      expect(asked.at(-1)).toContain("after=100");
    });
    await waitFor(() => {
      expect(table.getAttribute("aria-rowcount")).toBe("201");
    });
    expect(names(table).length).toBeLessThan(100);
  });

  it("keeps what is there when more cannot be loaded, and asks again only when somebody presses the button", async () => {
    const { asked, fail } = open("/questions");
    const table = await screen.findByRole("table", { name: "Questions" });
    fail(true);
    fireEvent.click(await screen.findByRole("button", { name: "Load more" }));
    const again = await screen.findByRole("button", { name: "Try again" });
    const before = asked.length;
    fireEvent.scroll(window);
    expect(names(table)[0]).toBe("Question 0000");
    expect(asked).toHaveLength(before);
    fail(false);
    fireEvent.click(again);
    await waitFor(() => {
      expect(table.getAttribute("aria-rowcount")).toBe("201");
    });
  });

  it("is loaded again as a whole after what is there could not be refreshed", async () => {
    const { asked, fail, router } = open("/questions");
    const table = await screen.findByRole("table", { name: "Questions" });
    fireEvent.click(await screen.findByRole("button", { name: "Load more" }));
    await waitFor(() => {
      expect(table.getAttribute("aria-rowcount")).toBe("201");
    });
    await act(() => router.navigate("/account"));
    fail(true);
    await act(() => router.navigate("/questions"));
    const again = await screen.findByRole("button", { name: "Try again" });
    questions = questions.map((item, n) => (n === 0 ? { ...item, name: "Another name" } : item));
    fail(false);
    const before = asked.length;
    fireEvent.click(again);
    await waitFor(() => {
      expect(names(screen.getByRole("table", { name: "Questions" }))[0]).toBe("Another name");
    });
    // The pages that were there, and no other one.
    expect(
      asked
        .slice(before)
        .filter((path) => !path.includes("item="))
        .map((path) => new URL(path, "http://localhost").searchParams.get("after")),
    ).toEqual([null, "100"]);
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it("is searched and filtered by the server", async () => {
    const { router } = open("/questions");
    await screen.findByRole("table", { name: "Questions" });
    const search = async (text: string) => {
      type(screen.getByRole("searchbox", { name: "Search questions" }), text);
      await waitFor(() => {
        expect(new URLSearchParams(router.state.location.search).get("search") ?? "").toBe(text);
      });
    };
    await search("question 0951");
    await waitFor(() => {
      expect(names(screen.getByRole("table", { name: "Questions" }))).toEqual(["Question 0951"]);
    });
    await search("no such");
    expect(await screen.findByText("Nothing found")).toBeDefined();
    await search("");
    // The filters beside the list count everything, also what is not loaded.
    const filters = screen.getByRole("navigation", { name: "Filters" });
    expect(within(filters).getByRole("link", { name: /^All\s*1,000$/ })).toBeDefined();
    fireEvent.click(within(filters).getByRole("link", { name: /^rare\s*1$/ }));
    await waitFor(() => {
      expect(names(screen.getByRole("table", { name: "Questions" }))).toEqual(["Question 0900"]);
    });
    // The search that was cleared does not come back.
    await waitFor(() => {
      expect(router.state.location.search).toBe("?tag=rare");
    });
    expect(screen.getByRole<HTMLInputElement>("searchbox", { name: "Search questions" }).value).toBe("");
  });

  it("has the last opened ones first, wherever they are in the list", async () => {
    localStorage.setItem("plotgres.recent.u1", `questions/${idOf("a", 700)} dashboards/${idOf("b", 250)}`);
    open("/questions");
    const table = await screen.findByRole("table", { name: "Questions" });
    await waitFor(() => {
      expect(names(table).slice(0, 2)).toEqual(["Question 0700", "Question 0000"]);
    });
  });

  it("is shown folder by folder, with favourites that are not loaded", async () => {
    const { router } = open(`/library?folder=${sales}`);
    const table = await screen.findByRole("table", { name: "Sales" });
    await waitFor(() => {
      expect(names(table)[0]).toBe("Question 0001");
    });
    await act(() => router.navigate("/library?view=favourites"));
    await waitFor(() => {
      expect(names(screen.getByRole("table", { name: "Favourites" }))).toEqual(["Question 0800"]);
    });
    await act(() => router.navigate("/library?view=recent"));
    expect(await screen.findByText("What you open in this browser appears here.")).toBeDefined();
  });

  it("is found completely with Go to", async () => {
    const { router } = open("/account");
    fireEvent.click(await screen.findByRole("button", { name: "Go to" }));
    type(await screen.findByRole("combobox", { name: "Go to" }), "board 0299");
    fireEvent.click(await screen.findByRole("option", { name: /Board 0299/ }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(`/dashboards/${idOf("b", 299)}`);
    });
  });

  it("has what is called as somebody typed first in Go to, however many others have the words", async () => {
    const last = questions.at(-1);
    if (last !== undefined) {
      questions[questions.length - 1] = { ...last, name: "Board" };
    }
    dashboards = dashboards.map((item, n) =>
      n === 299 ? { ...item, name: "board plan" } : { ...item, name: `The ${item.name}` },
    );
    const { router } = open("/account");
    fireEvent.click(await screen.findByRole("button", { name: "Go to" }));
    const field = await screen.findByRole("combobox", { name: "Go to" });
    type(field, "board");
    await screen.findByRole("option", { name: /^BoardQuestion/ });
    expect(
      within(screen.getByRole("listbox"))
        .getAllByRole("option")
        .slice(0, 3)
        .map(({ textContent }) => textContent),
    ).toEqual(["BoardQuestion on Shop in Sales", "board planDashboard", "The Board 0000Dashboard"]);
    fireEvent.keyDown(field, { key: "Enter" });
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(`/questions/${idOf("a", 999)}`);
    });
  });

  it("says beside an open dashboard that the rest could not be loaded, and tries again", async () => {
    vi.spyOn(Element.prototype, "clientHeight", "get").mockReturnValue(600);
    localStorage.setItem("plotgres.side", "shown"); // The window here is as narrow as a tablet, which begins without the list.
    const { asked, fail } = open(`/dashboards/${idOf("b", 0)}`);
    const side = await screen.findByRole("navigation", { name: "Dashboards" });
    const count = () => within(side).getAllByRole("listitem")[0]?.getAttribute("aria-setsize");
    await waitFor(() => {
      expect(count()).toBe("100");
    });
    fail(true);
    side.scrollTop = 1_000_000;
    fireEvent.scroll(side);
    const again = await within(side).findByRole("button", { name: "Try again" });
    expect(within(side).getByRole("alert").textContent).toContain("Not all dashboards could be loaded.");
    expect(count()).toBe("100");
    // It is not asked again and again.
    const before = asked.length;
    fireEvent.scroll(side);
    expect(asked).toHaveLength(before);
    fail(false);
    fireEvent.click(again);
    await waitFor(() => {
      expect(Number(count())).toBeGreaterThan(100);
    });
    expect(within(side).queryByRole("alert")).toBeNull();
  });

  it("names the open tabs, and drops those of what is gone", async () => {
    const { router, asked } = open(`/questions/${idOf("a", 950)}`);
    const tabs = await screen.findByRole("navigation", { name: "Open" });
    await act(() => router.navigate(`/questions/${idOf("a", 960)}`));
    await act(() => router.navigate("/account"));
    await waitFor(() => {
      expect(
        within(tabs)
          .getAllByRole("link")
          .map(({ textContent }) => textContent),
      ).toEqual(["Question 0950", "Question 0960", expect.stringContaining("account")]);
    });
    questions = questions.filter(({ id }) => id !== idOf("a", 950));
    const before = asked.length;
    await act(() => router.navigate("/questions"));
    await waitFor(() => {
      expect(asked.length).toBeGreaterThan(before);
    });
    await waitFor(() => {
      expect(within(tabs).queryByRole("link", { name: "Question 0950" })).toBeNull();
    });
    expect(within(tabs).getByRole("link", { name: "Question 0960" })).toBeDefined();
  });

  it("is not asked for in pages when all of it fits into the first one", async () => {
    questions = questions.slice(0, 3);
    dashboards = [];
    const { routes, asked } = open("/questions");
    routes["GET /api/questions"] = () => Response.json({ questions, more: false, total: 3 });
    routes["GET /api/dashboards"] = () => Response.json({ dashboards, more: false, total: 0 });
    expect(names(await screen.findByRole("table", { name: "Questions" }))).toHaveLength(3);
    expect(asked).toEqual([]);
  });
});
