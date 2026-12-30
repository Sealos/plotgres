import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { Card, Dashboard, Question } from "../api/types";
import { routes as pages } from "../routes";
import { clearDrafts, draftNames } from "../session/drafts";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion } from "../test/api";
import { type Handler, serve, signInRequired } from "../test/server";
import * as results from "./Figures";

const place = { x: 0, y: 0, width: 6, height: 4 };
const text: Card = { ...place, id: "t", kind: "text", status: "ready", title: "Note", body: "Paid orders" };
const asking = (question: Question): Card => ({
  ...place,
  y: 4,
  id: "a",
  kind: "question",
  status: "ready",
  title: "",
  question,
});
const rows = (value: string, version = 3) =>
  ndjson([sourceLine(version), columnsLine(["n", "text"]), [value], lastLine]);
const missing = () => Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 });
const settled = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve));
  });

function start(path: string, more: Record<string, Handler> = {}, cards: readonly Card[] = [text]) {
  const dashboard: Dashboard = {
    id: "d1",
    name: "Sales",
    description: "",
    refresh_seconds: null,
    version: 1,
    created_by: { id: "u1", name: "Ada" },
    folder_id: "00000000-0000-4000-8000-000000000001",
    owner: { id: "u1", name: "Ada" },
    tags: [],
    updated_at: "2026-01-31T12:00:00Z",
    filters: [],
    cards,
  };
  const state: { role: string; dashboard: Dashboard | undefined } = { role: "editor", dashboard };
  const server = serve({
    "GET /api/account": () => Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: state.role }),
    "GET /api/connections": () => Response.json({ connections: [{ id: "c1", name: "Shop", access: "sql" }] }),
    "GET /api/questions": () => Response.json({ questions: [{ ...testQuestion(), visualization_type: "table" }] }),
    "GET /api/questions/q1": () => Response.json(testQuestion()),
    "GET /api/dashboards": () => Response.json({ dashboards: state.dashboard === undefined ? [] : [state.dashboard] }),
    "GET /api/dashboards/d1": () => (state.dashboard === undefined ? missing() : Response.json(state.dashboard)),
    "POST /api/dashboards/d1/cards/a/run": () => rows("1"),
    "POST /api/questions/q1/run": () => rows("7"),
    ...more,
  });
  const router = createMemoryRouter(pages, { initialEntries: [path] });
  const page = render(<RouterProvider router={router} />);
  return { state, dashboard, router, ...page, ...server };
}

const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
async function rename(name: string) {
  fireEvent.click(await screen.findByRole("button", { name: "Name and refresh" }));
  fireEvent.input(screen.getByLabelText("Name"), { target: { value: name } });
  press("Apply");
  await screen.findByRole("heading", { name });
}
async function addQuestion() {
  fireEvent.click(await screen.findByRole("button", { name: "Add question" }));
  fireEvent.click(await screen.findByRole("checkbox", { name: /^Orders/ }));
  press("Add 1 question");
}
const conflict = () =>
  Response.json({ error: { code: "version_conflict", message: "Someone else changed it." } }, { status: 409 });

beforeEach(() => {
  clearDrafts();
});

describe("answers of cards", () => {
  it("draw only their own card again", async () => {
    const other = { ...asking(testQuestion({ id: "q2", name: "Returns" })), id: "b", y: 8 };
    const drawn = vi.spyOn(results, "isFigures");
    const { routes } = start("/dashboards/d1", { "POST /api/dashboards/d1/cards/b/run": () => rows("5") }, [
      asking(testQuestion()),
      other,
    ]);
    await waitFor(() => {
      expect(screen.getAllByRole("grid")).toHaveLength(2);
    });
    await settled();
    // Both are asked again, and only one has other rows before the other one answers.
    let answer: (response: Response) => void = () => undefined;
    routes["POST /api/dashboards/d1/cards/b/run"] = () =>
      new Promise<Response>((resolve) => {
        answer = resolve;
      });
    drawn.mockClear();
    press("Refresh");
    await waitFor(() => {
      expect(drawn).toHaveBeenCalledTimes(1);
    });
    await settled();
    expect(drawn).toHaveBeenCalledTimes(1);
    answer(rows("6"));
    await waitFor(() => {
      expect(drawn).toHaveBeenCalledTimes(2);
    });
  });

  it("are asked for as a refresh only when nobody pressed the button", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const card = "POST /api/dashboards/d1/cards/a/run";
    const { sent, state } = start("/dashboards/d1", {}, [asking(testQuestion())]);
    state.dashboard = { ...state.dashboard, refresh_seconds: 10 } as Dashboard;
    await waitFor(() => {
      expect(sent(card)).toHaveLength(1);
    });
    await screen.findByRole("grid");
    press("Refresh");
    await waitFor(() => {
      expect(sent(card)).toHaveLength(2);
    });
    await screen.findByText(/^Updated/);
    await act(() => vi.advanceTimersByTimeAsync(11_000));
    await waitFor(() => {
      expect(sent(card)).toHaveLength(3);
    });
    expect(sent(card).map((body) => (body as { refresh?: boolean }).refresh)).toEqual([undefined, undefined, true]);
    vi.useRealTimers();
  });

  it("are not shown under another version of their question", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { state, dashboard, routes } = start("/dashboards/d1", {}, [asking(testQuestion({ name: "January" }))]);
    // The rows themselves need a real browser.
    expect(await screen.findByRole("grid")).toBeDefined();
    const run = () =>
      new Promise<Response>((resolve) => {
        answer = resolve;
      });
    routes["POST /api/dashboards/d1/cards/a/run"] = run;

    // The same version keeps its rows until the new ones are there.
    press("Refresh");
    await settled();
    expect(screen.getByRole("grid")).toBeDefined();
    answer(rows("2"));
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });

    state.dashboard = { ...dashboard, cards: [asking(testQuestion({ name: "February", version: 4 }))] };
    press("Refresh");
    const card = await screen.findByRole("region", { name: "February" });
    expect(within(card).queryByRole("grid")).toBeNull();
    await settled();
    expect(within(card).queryByRole("grid")).toBeNull();
    answer(rows("3", 4));
    expect(await within(card).findByRole("grid")).toBeDefined();
  });

  it("can be cancelled and asked for again while they run", async () => {
    const card = "POST /api/dashboards/d1/cards/a/run";
    const { sent } = start("/dashboards/d1", { [card]: () => new Promise(() => undefined) }, [asking(testQuestion())]);
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(screen.getByText("Cancelled")).toBeDefined();
    expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    expect(document.activeElement).toBe(screen.getByRole("button", { name: "Refresh" }));

    press("Refresh");
    await waitFor(() => {
      expect(sent(card)).toHaveLength(2);
    });
    expect(screen.getByText("Running the query")).toBeDefined();
    press("Refresh");
    await waitFor(() => {
      expect(sent(card)).toHaveLength(3);
    });
  });

  it("can be asked for again with the key while they run", async () => {
    const card = "POST /api/dashboards/d1/cards/a/run";
    const { sent } = start("/dashboards/d1", { [card]: () => new Promise(() => undefined) }, [asking(testQuestion())]);
    await screen.findByRole("button", { name: "Cancel" });
    fireEvent.keyDown(document.body, { key: "r" });
    await waitFor(() => {
      expect(sent(card)).toHaveLength(2);
    });
  });

  it("show that they were cancelled if their answer was for an earlier version", async () => {
    const card = "POST /api/dashboards/d1/cards/a/run";
    const { routes, state, dashboard, sent } = start("/dashboards/d1", { [card]: () => rows("2") }, [
      asking(testQuestion()),
    ]);
    expect(await screen.findByRole("grid")).toBeDefined();
    routes[card] = () => new Promise(() => undefined);
    state.dashboard = { ...dashboard, cards: [asking(testQuestion({ version: 4 }))] };
    press("Refresh");
    await waitFor(() => {
      expect(sent(card)).toHaveLength(2);
    });
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(screen.getByText("Cancelled")).toBeDefined();
  });

  const january = asking(testQuestion({ name: "January" }));
  const february = testQuestion({ name: "February", version: 4 });

  it("come with the name of the version that ran, also in a restored draft", async () => {
    const routes = {
      "POST /api/dashboards/d1/cards/a/run": () => rows("2", 4),
      "GET /api/questions/q1": () => Response.json(february),
    };
    const first = start("/dashboards/d1", routes, [january, text]);
    expect(await within(await first.findByRole("region", { name: "February" })).findByRole("grid")).toBeDefined();
    expect(screen.getByRole("link", { name: "February" })).toBeDefined();
    await first.router.navigate("/dashboards/d1/edit");
    await rename("Mine");
    first.unmount();
    start("/dashboards/d1/edit", routes, [asking(february), text]);
    expect(await screen.findByRole("button", { name: "Move February" })).toBeDefined();
    expect(screen.queryByText("January")).toBeNull();
  });

  it("are not shown if the version that ran cannot be loaded", async () => {
    start(
      "/dashboards/d1",
      {
        "POST /api/dashboards/d1/cards/a/run": () => rows("2", 4),
        "GET /api/questions/q1": () =>
          Response.json({ error: { code: "internal_error", message: "No." } }, { status: 500 }),
      },
      [january],
    );
    expect(await screen.findByText(/The question of this card was changed just now/)).toBeDefined();
    expect(screen.queryByRole("grid")).toBeNull();
  });

  it("are not waited for once this person may not see the card any more", async () => {
    const { state, dashboard, routes } = start("/dashboards/d1", {}, [january]);
    await screen.findByRole("grid");
    routes["POST /api/dashboards/d1/cards/a/run"] = () => new Promise(() => undefined);
    state.dashboard = { ...dashboard, cards: [{ ...place, y: 4, id: "a", kind: "question", status: "no_access" }] };
    const hidden = state.dashboard;
    routes["GET /api/dashboards/d1"] = () => Response.json(dashboard);
    // The card runs, and then a sign-in in another tab loads the dashboard again.
    press("Refresh");
    await settled();
    routes["GET /api/dashboards/d1"] = () => Response.json(hidden);
    routes["GET /api/account"] = signInRequired;
    fireEvent.focus(window);
    await screen.findByRole("dialog", { name: "Your session has ended" });
    routes["GET /api/account"] = () =>
      Response.json({ id: "u1", name: "Ada", email: "ada@example.com", role: "editor" });
    fireEvent.focus(window);
    await screen.findByRole("region", { name: "No access" });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });
  });

  it("are not waited for once their card was discarded", async () => {
    const { routes } = start("/dashboards/d1/edit");
    routes["POST /api/questions/q1/run"] = () => new Promise(() => undefined);
    await addQuestion();
    expect(await screen.findByText("Running the query")).toBeDefined();
    fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: "Cancel" }));
    press("Discard changes");
    await screen.findByRole("button", { name: "Refresh" });
    await waitFor(() => {
      expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
    });
  });
});

describe("choices in the dialog about a newer version", () => {
  const open = async () => {
    let answer: (response: Response) => void = () => undefined;
    const page = start("/dashboards/d1/edit", { "PUT /api/dashboards/d1": conflict });
    await rename("Mine");
    press("Save");
    await screen.findByRole("alertdialog", { name: "Someone else saved a newer version" });
    page.routes["GET /api/dashboards/d1"] = () =>
      new Promise((resolve) => {
        answer = resolve;
      });
    return {
      ...page,
      theirs: async () => {
        answer(Response.json({ ...page.state.dashboard, name: "Theirs", version: 2 }));
        await settled();
      },
    };
  };

  it("do not count any more after going on with editing", async () => {
    const { theirs, sent } = await open();
    press("Discard mine and load theirs");
    press("Keep editing");
    await rename("Mine again");
    await theirs();
    expect(screen.getByRole("heading", { name: "Mine again" })).toBeDefined();

    press("Save");
    await screen.findByRole("alertdialog");
    press("Replace theirs with mine");
    press("Keep editing");
    await theirs();
    expect(sent("PUT /api/dashboards/d1")).toHaveLength(2);
  });

  it("load theirs otherwise", async () => {
    const { theirs } = await open();
    press("Discard mine and load theirs");
    await theirs();
    expect(await screen.findByRole("heading", { name: "Theirs" })).toBeDefined();
    expect(draftNames("u1")).toEqual([]);
  });
});

it.each(["/dashboards/d1", "/dashboards"])(
  "deleting or creating one at %s does not move a person who does something else",
  async (path) => {
    let answer: (response: Response) => void = () => undefined;
    const later = () =>
      new Promise<Response>((resolve) => {
        answer = resolve;
      });
    const { router, dashboard } = start(path, { "DELETE /api/dashboards/d1": later, "POST /api/dashboards": later });
    if (path === "/dashboards") {
      fireEvent.click(await screen.findByRole("button", { name: "New dashboard" }));
      fireEvent.input(screen.getByLabelText("Name"), { target: { value: "Costs" } });
      press("Create dashboard");
      press("Close");
    } else {
      fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
      fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
      press("Delete dashboard");
    }
    await router.navigate("/questions");
    await screen.findByRole("heading", { name: "Questions" });
    answer(
      path === "/dashboards"
        ? Response.json({ ...dashboard, id: "d2" }, { status: 201 })
        : new Response(null, { status: 204 }),
    );
    await settled();
    expect(router.state.location.pathname).toBe("/questions");
  },
);

it("does not add a question after its dialog was closed", async () => {
  let answer: (response: Response) => void = () => undefined;
  start("/dashboards/d1/edit", {
    "GET /api/questions/q1": () =>
      new Promise((resolve) => {
        answer = resolve;
      }),
  });
  await addQuestion();
  press("Close");
  answer(Response.json(testQuestion()));
  await settled();
  expect(screen.queryByRole("region", { name: "Orders" })).toBeNull();
});

describe("unsaved changes of a dashboard", () => {
  const mine = { name: "Your unsaved changes of Mine" };

  it("stay when the dashboard goes to the archive", async () => {
    const first = start("/dashboards/d1/edit");
    await rename("Mine");
    first.unmount();
    const { state, router } = start("/dashboards/d1", {
      "DELETE /api/dashboards/d1": () => {
        state.dashboard = undefined;
        return new Response(null, { status: 204 });
      },
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    fireEvent.click(await screen.findByRole("button", { name: "Delete dashboard" }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/dashboards");
    });
    expect(draftNames("u1")).toEqual(["dashboard.d1"]);
    expect((await screen.findByRole("region", mine)).textContent).toContain("If it is in the archive, restore it");
  });

  it("send the tags from which the person began", async () => {
    const { sent } = start("/dashboards/d1/edit", { "PUT /api/dashboards/d1": conflict });
    fireEvent.click(await screen.findByRole("button", { name: "Name and refresh" }));
    fireEvent.change(await screen.findByLabelText(/^Tags/), { target: { value: "new," } });
    press("Apply");
    press("Save");
    await waitFor(() => {
      expect(sent("PUT /api/dashboards/d1")).toMatchObject([{ tags: ["new"], known_tags: [] }]);
    });
  });

  it("can be saved as a new one after somebody deleted it", async () => {
    const created = {
      id: "d2",
      name: "Mine",
      description: "",
      refresh_seconds: null,
      version: 1,
      filters: [],
      cards: [],
      updated_at: "",
    };
    const { state, router, sent } = start(
      "/dashboards/d1/edit",
      {
        "PUT /api/dashboards/d1": missing,
        "POST /api/dashboards": () => Response.json(created, { status: 201 }),
        "GET /api/dashboards/d2": () => Response.json(created),
        "GET /api/library/items?limit=200&item=question%2Fq8&item=question%2Fq1": () =>
          Response.json({ items: [{ ...testQuestion(), visualization_type: "table" }], next_after: null }),
      },
      [text, asking(testQuestion({ id: "q8", name: "Deleted" }))],
    );
    await rename("Mine");
    await addQuestion();
    await screen.findByRole("region", { name: "Orders" });
    state.dashboard = undefined;
    press("Save");
    const offer = await screen.findByRole("region", mine);
    expect(offer.textContent).toContain("Paid orders");
    fireEvent.click(within(offer).getByRole("button", { name: "Save as a new dashboard" }));
    await waitFor(() => {
      expect(router.state.location.pathname).toBe("/dashboards/d2");
    });
    expect(sent("POST /api/dashboards")).toMatchObject([
      {
        name: "Mine",
        cards: [
          { kind: "text", title: "Note", body: "Paid orders" },
          { kind: "question", question_id: "q1" },
        ],
      },
    ]);
    expect(screen.getAllByText(/Without a card whose question is gone/).length).toBeGreaterThan(0);
    expect(draftNames("u1")).toEqual([]);
  });

  it("says which filters do nothing any more when it is saved as a new one", async () => {
    const parameter = { name: "city", label: "", type: "text", default_value: null, required: false } as const;
    const created = {
      id: "d2",
      name: "Mine",
      description: "",
      refresh_seconds: null,
      version: 1,
      filters: [],
      cards: [],
      tags: [],
      updated_at: "",
    };
    const filter = { name: "city", label: "City", type: "text", default_value: null, locked: false };
    sessionStorage.setItem(
      "plotgres.draft.u1.dashboard.gone",
      JSON.stringify({
        version: 1,
        details: { name: "Mine", description: "", refresh_seconds: null, filters: [filter] },
        cards: [
          {
            key: "c",
            kind: "question",
            status: "ready",
            title: "",
            question: testQuestion({ parameters: [parameter] }),
            mappings: [{ parameter: "city", filter: "city" }],
            place: { x: 0, y: 0, width: 6, height: 4 },
          },
        ],
      }),
    );
    const { sent } = start("/dashboards", {
      "GET /api/questions/q1": () => Response.json(testQuestion({ version: 4 })),
      "POST /api/dashboards": () => Response.json(created, { status: 201 }),
      "GET /api/dashboards/d2": () => Response.json(created),
      "GET /api/library/items?limit=200&item=question%2Fq1": () =>
        Response.json({ items: [{ ...testQuestion(), visualization_type: "table" }], next_after: null }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Save as a new dashboard" }));
    expect((await screen.findAllByText(/because its question changed: City on Orders\./)).length).toBeGreaterThan(0);
    expect(sent("POST /api/dashboards")).toMatchObject([{ cards: [{ question_id: "q1", mappings: [] }] }]);
  });

  it("can be copied by someone who may not edit any more, also from the list", async () => {
    const { state, router } = start("/dashboards/d1/edit");
    await rename("Mine");
    state.role = "viewer";
    await waitFor(() => {
      fireEvent.focus(window);
      expect(screen.getByRole("region", mine).textContent).toContain("Paid orders");
    });
    expect(screen.queryByRole("button", { name: "Save as a new dashboard" })).toBeNull();
    await router.navigate("/dashboards");
    await screen.findByRole("heading", { name: "Dashboards" });
    const offer = await screen.findByRole("region", mine);
    fireEvent.click(within(offer).getByRole("button", { name: "Discard it" }));
    expect(screen.queryByRole("region", mine)).toBeNull();
    expect(draftNames("u1")).toEqual([]);
  });

  it("survive a reload, with the answers of new cards, but not a decision to discard them", async () => {
    const first = start("/dashboards/d1/edit");
    await rename("Mine");
    await addQuestion();
    await screen.findByRole("region", { name: "Orders" });
    expect(JSON.stringify(sessionStorage)).not.toContain("select 1");
    first.unmount();

    const { sent } = start("/dashboards/d1/edit");
    expect(await screen.findByRole("heading", { name: "Mine" })).toBeDefined();
    expect(await screen.findByRole("grid")).toBeDefined();
    expect(sent("POST /api/questions/q1/run")).toHaveLength(1);
    fireEvent.click(within(screen.getByRole("main")).getByRole("button", { name: "Cancel" }));
    press("Discard changes");
    expect(await screen.findByRole("heading", { name: "Sales" })).toBeDefined();
    expect(draftNames("u1")).toEqual([]);
  });

  it("come back with the questions of today, also for a card that someone else removed", async () => {
    const saved = asking(testQuestion({ id: "q8", name: "Removed" }));
    const first = start("/dashboards/d1/edit", {}, [text, saved]);
    await rename("Mine");
    await addQuestion();
    await screen.findByRole("region", { name: "Orders" });
    first.unmount();
    start("/dashboards/d1/edit", {
      "GET /api/questions/q1": () => Response.json(testQuestion({ name: "Orders today", version: 4 })),
      "POST /api/questions/q1/run": () => rows("7", 4),
      "GET /api/questions/q8": () => Response.json(testQuestion({ id: "q8", name: "Removed" })),
      "POST /api/questions/q8/run": () => rows("8"),
    });
    for (const name of ["Orders today", "Removed"]) {
      expect(await within(await screen.findByRole("region", { name })).findByRole("grid")).toBeDefined();
    }
  });

  it("are gone if they were saved while the role changed", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { state, dashboard } = start("/dashboards/d1/edit", {
      "PUT /api/dashboards/d1": () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    });
    await rename("Mine");
    press("Save");
    state.role = "viewer";
    await waitFor(() => {
      fireEvent.focus(window);
      expect(screen.getByRole("region", mine)).toBeDefined();
    });
    state.dashboard = { ...dashboard, name: "Mine", version: 2 };
    answer(Response.json(state.dashboard));
    await waitFor(() => {
      expect(screen.queryByRole("region", mine)).toBeNull();
    });
    expect(draftNames("u1")).toEqual([]);
  });

  it("survive the deletion that this person confirmed before", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { state, router } = start("/dashboards/d1", {
      "DELETE /api/dashboards/d1": () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    });
    fireEvent.click(await screen.findByRole("button", { name: "More for this dashboard" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete" }));
    press("Delete dashboard");
    press("Cancel");
    await router.navigate("/dashboards/d1/edit");
    await rename("Mine");
    state.dashboard = undefined;
    answer(new Response(null, { status: 204 }));
    expect(await screen.findByRole("region", mine)).toBeDefined();
  });

  it("keep their previews when an earlier save arrives", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { dashboard, router } = start("/dashboards/d1/edit", {
      "PUT /api/dashboards/d1": () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    });
    await rename("Mine");
    press("Save");
    void router.navigate("/dashboards/d1");
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    fireEvent.click(await screen.findByRole("link", { name: "Edit" }));
    await addQuestion();
    await screen.findByRole("grid");
    answer(Response.json({ ...dashboard, name: "Mine", version: 2 }));
    await settled();
    expect(screen.getByRole("grid")).toBeDefined();
  });

  it("do not call a person back who left while it was saved", async () => {
    let answer: (response: Response) => void = () => undefined;
    const { state, router } = start("/dashboards/d1/edit", {
      "PUT /api/dashboards/d1": () =>
        new Promise((resolve) => {
          answer = resolve;
        }),
    });
    await rename("Mine");
    press("Save");
    void router.navigate("/questions");
    fireEvent.click(await screen.findByRole("button", { name: "Discard changes" }));
    await screen.findByRole("heading", { name: "Questions" });
    answer(Response.json({ ...state.dashboard, name: "Mine", version: 2 }));
    await settled();
    expect(router.state.location.pathname).toBe("/questions");
  });
});
