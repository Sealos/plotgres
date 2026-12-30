import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { DashboardSummary, Folder, QuestionSummary } from "../api/types";
import { folderOptions, isWithin, nameOfFolder, topFolder } from "../app/folders";
import { withFacet } from "../app/library";
import { droppedItems } from "../app/moving";
import { TagsField } from "../app/TagsField";
import { routes } from "../routes";
import { SessionContext } from "../session/session";
import { testQuestion, testSession } from "../test/api";
import { Dialog } from "../ui";

const id = (digit: number) => `${String(digit).repeat(8)}-0000-4000-8000-000000000000`;
const [sales, italy, stock] = [id(1), id(2), id(3)];
const folders: Folder[] = [
  { id: topFolder, name: "Team", parent_id: null },
  { id: italy, name: "Italy", parent_id: sales },
  { id: sales, name: "Sales", parent_id: topFolder },
  { id: stock, name: "Stock", parent_id: topFolder },
];
const author = { id: "u1", name: "Ada" };
const shared = { description: "", created_by: author, owner: author, updated_at: "2026-01-31T12:00:00Z" };
const dashboard = (key: number, name: string, folder_id: string, tags: string[] = []): DashboardSummary => ({
  ...shared,
  id: id(key),
  name,
  folder_id,
  tags,
  refresh_seconds: null,
  version: 1,
});
const question = (
  key: number,
  name: string,
  folder_id: string,
  tags: string[] = [],
  changes: Partial<QuestionSummary> = {},
): QuestionSummary => ({
  ...shared,
  id: id(key),
  name,
  folder_id,
  tags,
  connection: { id: "c1", name: "Shop" },
  access: "sql",
  kind: "sql",
  visualization_type: "table",
  ...changes,
});

let role: string;
let requests: { method: string; path: string; body: unknown }[];
let refuse: Record<string, { status: number; code: string; message: string }>;
let preview: {
  moved: { id: string; name: string }[];
  copied: { id: string; name: string }[];
  reports?: object[];
  alerts?: object[];
  public_links?: number;
};
let archive: object[];
let visitorEvents: { id: string; name: string; folder_id: string }[] | undefined;
/** What was asked before something moved. */
let asked: unknown[];
beforeEach(() => {
  localStorage.clear();
  sessionStorage.clear();
  role = "administrator";
  requests = [];
  refuse = {};
  preview = { moved: [], copied: [] };
  visitorEvents = [];
  asked = [];
  archive = [
    {
      kind: "question",
      id: id(9),
      name: "Old numbers",
      owner: author,
      connection: { id: "c1", name: "Shop" },
      updated_at: shared.updated_at,
      archived_at: shared.updated_at,
      archived_by: { id: "u2", name: "Bo" },
    },
  ];
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, options: RequestInit = {}) => {
      const { method = "GET" } = options;
      if (path === "/api/library/move/preview") {
        asked.push(JSON.parse(options.body as string));
        return Promise.resolve(
          visitorEvents === undefined
            ? Response.json({ error: { code: "internal_error", message: "It broke." } }, { status: 500 })
            : Response.json({ visitor_events: visitorEvents }),
        );
      }
      if (method !== "GET") {
        requests.push({ method, path, body: typeof options.body === "string" ? JSON.parse(options.body) : undefined });
        const refusal = refuse[path];
        if (path === "/api/library/transfer/preview" && refusal === undefined) {
          return Promise.resolve(Response.json({ reports: [], alerts: [], public_links: 0, ...preview }));
        }
        if (method === "POST" && path === "/api/questions") {
          return Promise.resolve(Response.json(testQuestion({ id: id(8), name: "Orders (copy)" }), { status: 201 }));
        }
        return Promise.resolve(
          refusal === undefined
            ? new Response(null, { status: 204 })
            : Response.json({ error: refusal }, { status: refusal.status }),
        );
      }
      const answers: Record<string, unknown> = {
        "/api/account": { ...author, email: "ada@example.com", role },
        "/api/connections": { connections: [{ id: "c1", name: "Shop", access: "sql" }] },
        "/api/folders": { folders },
        "/api/library/owners": { owners: [author, { id: "u2", name: "Bo" }] },
        "/api/library/archive": { items: archive },
        [`/api/questions/${id(6)}`]: testQuestion({
          id: id(6),
          name: "Orders",
          folder_id: sales,
          tags: ["daily"],
          updated_by: { id: "u2", name: "Bo" },
          updated_with_token: true,
        }),
        [`/api/questions/${id(6)}/usage`]: {
          dashboards: [{ id: id(4), name: "Overview" }],
          filters: [{ dashboard: { id: id(5), name: "Rome" }, name: "Town" }],
          alerts: [{ id: "a1", name: "No orders" }],
          questions: [{ id: id(5), name: "Average order" }],
          clicks: [{ id: id(9), name: "Draft" }],
        },
        [`/api/dashboards/${id(4)}`]: { ...dashboard(4, "Overview", topFolder), cards: [], filters: [] },
        [`/api/dashboards/${id(4)}/usage`]: { reports: [{ id: "r1", name: "Weekly" }], clicks: [], public_links: 2 },
        [`/api/dashboards/${id(5)}/usage`]: { reports: [], clicks: [], public_links: 1, visitor_events: visitorEvents },
        ...(visitorEvents === undefined ? {} : { [`/api/folders/${italy}/usage`]: { visitor_events: visitorEvents } }),
        "/api/library/search?q=pallet_count": { items: [{ kind: "question", id: id(8) }] },
        "/api/library/private": {
          items: [
            {
              kind: "dashboard",
              id: id(9),
              name: "Plans",
              owner: { id: "u3", name: "Cleo" },
              connection: null,
              updated_at: shared.updated_at,
            },
          ],
        },
        "/api/dashboards": {
          dashboards: [
            dashboard(4, "Overview", topFolder, ["daily"]),
            dashboard(5, "Rome", italy, ["money"]),
            dashboard(9, "Draft", "personal"),
          ],
        },
        "/api/questions": {
          questions: [
            question(6, "Orders", sales, ["daily", "money"]),
            question(7, "Returns", sales, [], { access: "view" }),
            question(8, "Pallets", stock),
          ],
        },
      };
      return Promise.resolve(
        path in answers
          ? Response.json(answers[path])
          : Response.json({ error: { code: "not_found", message: "Nothing here." } }, { status: 404 }),
      );
    }),
  );
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function open(path: string) {
  const router = createMemoryRouter(routes, { initialEntries: [path] });
  render(<RouterProvider router={router} />);
  return { router, search: () => new URLSearchParams(router.state.location.search) };
}
const table = (name: string) => screen.findByRole("table", { name });
/** The links that name the rows. */
const names = (of: HTMLElement) =>
  within(of)
    .getAllByRole("rowheader")
    .flatMap((row) =>
      within(row)
        .queryAllByRole("link")
        .map(({ textContent }) => textContent),
    );
const press = (name: string | RegExp, role: "button" | "menuitem" = "button") => {
  fireEvent.click(screen.getByRole(role, { name }));
};

describe("folders", () => {
  it("are named by where they are", () => {
    expect(nameOfFolder(folders, italy)).toBe("Sales / Italy");
    expect(nameOfFolder(folders, topFolder)).toBe("Team");
    expect(nameOfFolder(folders, "gone")).toBe("");
    expect(isWithin(folders, sales, italy)).toBe(true);
    expect(isWithin(folders, italy, sales)).toBe(false);
    expect(folderOptions(folders).map(({ label }) => label)).toEqual([
      "Team",
      "\u2003Sales",
      "\u2003\u2003Italy",
      "\u2003Stock",
    ]);
  });

  it("show what is in them, and a search also looks into those inside", async () => {
    const { search } = open(`/library?folder=${sales}`);
    expect(names(await table("Sales"))).toEqual(["Italy", "Orders", "Returns"]);
    fireEvent.input(screen.getByRole("searchbox", { name: "Search the library" }), { target: { value: "r" } });
    expect(names(await table("Sales"))).toEqual(["Orders", "Returns", "Rome"]);
    // The address follows, and can be given to somebody else.
    await waitFor(() => {
      expect(search().get("search")).toBe("r");
    });
    expect(search().get("folder")).toBe(sales);
  });

  it("are left out of the lists of one kind, which they narrow together with tags", async () => {
    const { search } = open(`/questions?folder=${sales}&tag=daily&tag=money&search=ord`);
    expect(names(await table("Questions"))).toEqual(["Orders"]);
    expect(screen.getByRole<HTMLInputElement>("searchbox", { name: "Search questions" }).value).toBe("ord");
    fireEvent.click(screen.getByRole("link", { name: "Remove the filter daily" }));
    await waitFor(() => {
      expect(search().getAll("tag")).toEqual(["money"]);
    });
    expect(search().get("search")).toBe("ord");
  });

  it("say what visitors stop to see when a dashboard or a folder moves", async () => {
    visitorEvents = [
      { id: "e1", name: "Release", folder_id: sales },
      { id: "e2", name: "New year", folder_id: topFolder },
    ];
    open(`/library?folder=${italy}`);
    await table("Italy");
    press("Actions for Rome");
    press("Move to a folder", "menuitem");
    const dialog = within(await screen.findByRole("dialog"));
    fireEvent.change(await dialog.findByLabelText("Folder"), { target: { value: id(3) } });
    // What is in the folder at the top is on every chart.
    expect(
      await dialog.findByText("Visitors of public links and other sites do not see this event any more: Release."),
    ).toBeDefined();
    fireEvent.change(dialog.getByLabelText("Folder"), { target: { value: sales } });
    expect(dialog.queryByText(/do not see/)).toBeNull();
    fireEvent.change(dialog.getByLabelText("Folder"), { target: { value: "personal" } });
    expect(
      dialog.getByText("Visitors of public links and other sites do not see these events any more: Release, New year."),
    ).toBeDefined();
    fireEvent.change(dialog.getByLabelText("Folder"), { target: { value: id(3) } });
    fireEvent.click(dialog.getByRole("button", { name: "Move" }));
    expect(
      await screen.findByText(
        "It is in Stock now. Visitors of public links and other sites do not see this event any more: Release.",
      ),
    ).toBeDefined();
  });

  it("say what visitors stop to see when they move themselves", async () => {
    visitorEvents = [
      { id: "e1", name: "Release", folder_id: sales },
      { id: "e3", name: "Inside", folder_id: italy },
    ];
    open(`/library?folder=${italy}`);
    await table("Italy");
    press("More for this folder");
    press("Move folder", "menuitem");
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.queryByText(/do not see/)).toBeNull();
    fireEvent.change(dialog.getByLabelText("Inside of"), { target: { value: topFolder } });
    expect(
      await dialog.findByText("Visitors of public links and other sites do not see this event any more: Release."),
    ).toBeDefined();
  });

  it("say that visitors may stop to see events if nobody could find that out", async () => {
    visitorEvents = undefined;
    open(`/library?folder=${italy}`);
    await table("Italy");
    press("Actions for Rome");
    press("Move to a folder", "menuitem");
    const dialog = within(await screen.findByRole("dialog"));
    fireEvent.change(await dialog.findByLabelText("Folder"), { target: { value: id(3) } });
    expect(await dialog.findByText(/^Plotgres could not find out which events visitors see there/)).toBeDefined();
    fireEvent.click(dialog.getByRole("button", { name: "Move" }));
    expect(
      await screen.findByText(
        /^It is in Stock now\. Plotgres could not find out which events visitors see there\. .* may permanently lose some of them\.$/,
      ),
    ).toBeDefined();
    press("More for this folder");
    press("Move folder", "menuitem");
    const folder = within(await screen.findByRole("dialog"));
    fireEvent.change(folder.getByLabelText("Inside of"), { target: { value: topFolder } });
    expect(await folder.findByText(/^Plotgres could not find out which events visitors see there/)).toBeDefined();
  });

  it("ask once for all dashboards that are dropped on them, however many", async () => {
    visitorEvents = [{ id: "e1", name: "Release", folder_id: italy }];
    open("/library");
    await table("Library");
    const ids = Array.from(
      { length: 30 },
      (_, index) => `${String(index).padStart(8, "0")}-0000-4000-8000-000000000000`,
    );
    const data = new Map([
      [
        "application/x-plotgres-items",
        [...ids.map((each) => `${location.origin}/dashboards/${each}`), `${location.origin}/questions/${id(8)}`].join(
          " ",
        ),
      ],
    ]);
    const dataTransfer = { types: [...data.keys()], getData: (type: string) => data.get(type) ?? "" };
    fireEvent.drop(within(screen.getByRole("navigation", { name: "Filters" })).getByRole("link", { name: /^Sales/ }), {
      dataTransfer,
    });
    expect(
      await screen.findByText(
        "31 items are in Sales now. Visitors of public links and other sites do not see this event any more: Release.",
      ),
    ).toBeDefined();
    expect(asked).toEqual([{ items: ids.map((each) => ({ kind: "dashboard", id: each })) }]);
  });

  it("take what is dropped on them, also a link to one item", async () => {
    open("/library");
    await table("Library");
    const data = new Map([["text/uri-list", `${location.origin}/questions/${id(8)}`]]);
    const dataTransfer = { types: [...data.keys()], getData: (type: string) => data.get(type) ?? "" };
    const side = within(screen.getByRole("navigation", { name: "Filters" }));
    fireEvent.drop(side.getByRole("link", { name: /^Italy/ }), { dataTransfer });
    await waitFor(() => {
      expect(requests).toEqual([
        {
          method: "POST",
          path: "/api/library/move",
          body: { items: [{ kind: "question", id: id(8) }], folder_id: italy },
        },
      ]);
    });
    expect(await screen.findByText("It is in Sales / Italy now.")).toBeDefined();
  });

  it("ignore links to other places", () => {
    const from = (text: string) =>
      droppedItems({ getData: (type: string) => (type === "text/uri-list" ? text : "") } as unknown as DataTransfer);
    expect(from(`https://example.com/questions/${id(8)}`)).toEqual([]);
    expect(from(`${location.origin}/questions/new`)).toEqual([]);
    expect(from(`${location.origin}/dashboards/${id(4)}?a=1`)).toEqual([{ kind: "dashboard", id: id(4) }]);
  });

  it("can be deleted after saying what happens to their contents", async () => {
    const { router } = open(`/library?folder=${italy}`);
    await table("Italy");
    press("More for this folder");
    press("Delete folder", "menuitem");
    const dialog = await screen.findByRole("alertdialog", { name: "Delete the folder Italy?" });
    expect(
      within(dialog).getByRole<HTMLInputElement>("radio", { name: "Move everything in it to Sales" }).checked,
    ).toBe(true);
    fireEvent.click(within(dialog).getByRole("radio", { name: /into the archive/ }));
    expect(dialog.textContent).toContain("Their public links stop at once");
    expect(dialog.textContent).not.toContain("on every chart");
    fireEvent.click(within(dialog).getByRole("button", { name: "Delete folder" }));
    await waitFor(() => {
      expect(requests).toEqual([{ method: "DELETE", path: `/api/folders/${italy}?contents=archive`, body: undefined }]);
    });
    await waitFor(() => {
      expect(router.state.location.search).toBe(`?folder=${sales}`);
    });
  });
});

it("finds what an author made in every folder", async () => {
  open("/library?author=u1");
  expect(names(await table("Library"))).toContain("Rome");
});

it("does not keep the choice to archive for the next folder", async () => {
  const { router } = open(`/library?folder=${italy}`);
  await table("Italy");
  const ask = async () => {
    press("More for this folder");
    press("Delete folder", "menuitem");
    return within(await screen.findByRole("alertdialog"));
  };
  fireEvent.click((await ask()).getByRole("radio", { name: /into the archive/ }));
  press("Cancel");
  await act(() => router.navigate(`/library?folder=${stock}`));
  await table("Stock");
  const dialog = await ask();
  expect(dialog.getByRole<HTMLInputElement>("radio", { name: /^Move everything/ }).checked).toBe(true);
  // The folder above is the one at the top.
  expect(dialog.getByText(/The events then appear on every chart\./)).toBeDefined();
});

describe("several items", () => {
  it("are moved together with the keyboard, without those that the person may not change", async () => {
    open(`/library?folder=${sales}&search=r`);
    await table("Sales");
    expect(screen.getByRole<HTMLInputElement>("checkbox", { name: "Choose Returns" }).disabled).toBe(true);
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Orders" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Rome" }));
    expect(screen.getByText("2 items selected")).toBeDefined();
    press("Move to a folder");
    const field = await screen.findByLabelText<HTMLSelectElement>("Folder");
    // They are in different folders, so none is suggested.
    expect(field.value).toBe("");
    expect(screen.getByRole<HTMLButtonElement>("button", { name: "Move" }).disabled).toBe(true);
    fireEvent.change(field, { target: { value: stock } });
    press("Move");
    await waitFor(() => {
      expect(requests[0]?.body).toEqual({
        items: [
          { kind: "question", id: id(6) },
          { kind: "dashboard", id: id(5) },
        ],
        folder_id: stock,
      });
    });
    // It is suggested the next time.
    await waitFor(() => {
      expect(localStorage.getItem("plotgres.folder.u1")).toBe(stock);
    });
  });

  it("cannot be chosen by viewers", async () => {
    role = "viewer";
    open("/library");
    await table("Library");
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button", { name: "New folder" })).toBeNull();
  });
});

describe("the personal folder", () => {
  it("is shared with its questions, after the person agreed", async () => {
    open(`/library?folder=personal`);
    expect(await screen.findByText(/Only you and administrators can see/)).toBeDefined();
    expect(names(await table("Personal"))).toEqual(["Draft"]);
    expect(screen.getByText("Private")).toBeDefined();
    refuse["/api/library/move"] = {
      status: 409,
      code: "private_question",
      message: "Draft has the private question Costs.",
    };
    press("Actions for Draft");
    press("Move to a folder", "menuitem");
    fireEvent.change(await screen.findByLabelText("Folder"), { target: { value: sales } });
    expect(screen.getByText(/^If someone made a public link to it/)).toBeDefined();
    press("Move");
    fireEvent.click(await screen.findByLabelText("Move its private questions too"));
    refuse = {};
    press("Move");
    await waitFor(() => {
      expect(requests[1]?.body).toEqual({
        items: [{ kind: "dashboard", id: id(9) }],
        folder_id: sales,
        with_questions: true,
      });
    });
  });

  it("of others is a list for administrators, who give it to somebody else", async () => {
    open("/library");
    await table("Library");
    fireEvent.click(screen.getByRole("link", { name: "Private to others" }));
    expect(names(await table("Private to others"))).toEqual(["Plans"]);
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Plans" }));
    press("Change the owner");
    fireEvent.change(await screen.findByLabelText("New owner"), { target: { value: "u2" } });
    const give = within(screen.getByRole("dialog")).getByRole<HTMLButtonElement>("button", {
      name: "Change the owner",
    });
    await waitFor(() => {
      expect(give.disabled).toBe(false);
    });
    fireEvent.click(give);
    expect(await screen.findByText("Plans belongs to Bo now.")).toBeDefined();
    expect(requests[1]?.body).toEqual({
      items: [{ kind: "dashboard", id: id(9) }],
      owner_id: "u2",
      with_questions: true,
    });
  });

  it("says before it is given away what goes along and what is copied", async () => {
    preview = {
      moved: [{ id: id(1), name: "Costs" }],
      copied: [
        { id: id(2), name: "Margins" },
        { id: id(3), name: "Wages" },
      ],
      reports: [{ id: "r1", name: "Weekly" }],
      alerts: [],
      public_links: 2,
    };
    refuse["/api/library/transfer/preview"] = { status: 500, code: "internal_error", message: "It broke." };
    open("/library?folder=personal");
    await table("Personal");
    press("Actions for Draft");
    press("Give to someone else", "menuitem");
    const dialog = within(await screen.findByRole("dialog"));
    // It is theirs already, so nothing would happen.
    await dialog.findByLabelText("New owner");
    expect(requests).toEqual([]);
    fireEvent.change(dialog.getByLabelText("New owner"), { target: { value: "u2" } });
    expect(
      await dialog.findByText("Plotgres could not find out what else moves to the new owner. It broke."),
    ).toBeDefined();
    expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Change the owner" }).disabled).toBe(true);
    refuse = {};
    press("Try again");
    expect(await dialog.findByText("This private question moves too: Costs.")).toBeDefined();
    expect(
      dialog.getByText(
        "These stay with the people who created them, and stop when those people cannot see it any more: reports (Weekly), 2 public links.",
      ),
    ).toBeDefined();
    expect(
      dialog.getByText(/^The new owner gets copies of these private questions, .* needs them: Margins, Wages\.$/),
    ).toBeDefined();
    expect(dialog.getByRole<HTMLButtonElement>("button", { name: "Change the owner" }).disabled).toBe(false);
  });

  it("of others says what goes along before an administrator takes something", async () => {
    preview = { moved: [{ id: id(1), name: "Costs" }], copied: [] };
    open("/library?view=others");
    await table("Private to others");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Plans" }));
    press("Move to a folder");
    const field = await screen.findByLabelText<HTMLSelectElement>("Folder");
    expect(field.value).toBe("");
    fireEvent.change(field, { target: { value: "personal" } });
    expect(await screen.findByText("This private question moves too: Costs.")).toBeDefined();
    press("Move");
    await waitFor(() => {
      expect(requests[1]?.body).toEqual({ items: [{ kind: "dashboard", id: id(9) }], folder_id: "personal" });
    });
  });

  it("is found from the top with a search or a filter, and marked", async () => {
    open("/library?author=u1");
    const all = await table("Library");
    expect(names(all)).toEqual(["Draft", "Orders", "Overview", "Pallets", "Returns", "Rome"]);
    expect(within(within(all).getByRole("rowheader", { name: /Draft/ })).getByText("Private")).toBeDefined();
    expect(within(all).getAllByText("Private")).toHaveLength(1);
    cleanup();
    open("/library?search=draft");
    expect(names(await table("Library"))).toEqual(["Draft"]);
    cleanup();
    // It is in no folder of the team, and what is at the top is only what is there.
    open(`/library?folder=${sales}&author=u1`);
    expect(names(await table("Sales"))).toEqual(["Orders", "Returns", "Rome"]);
    cleanup();
    open("/library");
    expect(names(await table("Library"))).not.toContain("Draft");
  });

  it("of others is not offered to editors", async () => {
    role = "editor";
    open("/library?view=others");
    await table("Library");
    expect(screen.queryByRole("link", { name: "Private to others" })).toBeNull();
  });
});

it("suggests the folder where something is, and moves it only to another one", async () => {
  localStorage.setItem("plotgres.folder.u1", stock);
  open(`/library?folder=${sales}`);
  await table("Sales");
  press("Actions for Orders");
  press("Move to a folder", "menuitem");
  const field = await screen.findByLabelText<HTMLSelectElement>("Folder");
  const move = () => screen.getByRole<HTMLButtonElement>("button", { name: "Move" });
  expect(field.value).toBe(sales);
  expect(move().disabled).toBe(true);
  fireEvent.change(field, { target: { value: italy } });
  expect(move().disabled).toBe(false);
  fireEvent.change(field, { target: { value: sales } });
  expect(move().disabled).toBe(true);
});

describe("the archive", () => {
  it("keeps unsaved changes until something is deleted permanently", async () => {
    const key = `plotgres.draft.u1.${id(6)}`;
    sessionStorage.setItem(key, JSON.stringify({ connectionId: "c1", name: "Orders", sql: "select 2" }));
    sessionStorage.setItem(
      `plotgres.draft.u1.${id(9)}`,
      JSON.stringify({ connectionId: "c1", name: "Old numbers", sql: "select 3" }),
    );
    open(`/library?folder=${sales}`);
    await table("Sales");
    press("Actions for Orders");
    press("Delete", "menuitem");
    fireEvent.click(await screen.findByRole("button", { name: "Delete question" }));
    expect(await screen.findByText("Orders is in the archive now.")).toBeDefined();
    expect(sessionStorage.getItem(key)).toContain("select 2");
    fireEvent.click(screen.getByRole("link", { name: "Archive" }));
    await table("Archive");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Old numbers" }));
    press("Delete permanently");
    fireEvent.click(await screen.findByRole("button", { name: "Delete question" }));
    expect(await screen.findByText("Old numbers was deleted permanently.")).toBeDefined();
    expect(sessionStorage.getItem(`plotgres.draft.u1.${id(9)}`)).toBeNull();
    expect(sessionStorage.getItem(key)).toContain("select 2");
  });

  it("has the right words for several items", async () => {
    archive = [
      ...archive,
      { ...archive[0], id: id(1), name: "Older numbers" },
      { ...archive[0], kind: "dashboard", id: id(2), name: "Old board", connection: null },
    ];
    open(`/library?folder=${sales}&search=r`);
    await table("Sales");
    const ask = async (button: string, ...chosen: string[]) => {
      for (const name of chosen) {
        fireEvent.click(screen.getByRole("checkbox", { name: `Choose ${name}` }));
      }
      press(button);
      return screen.findByRole("alertdialog");
    };
    const mixed = await ask("Delete", "Orders", "Rome");
    expect(within(mixed).getByRole("heading").textContent).toBe("Delete 2 items?");
    expect(mixed.textContent).toContain(
      "You can restore them from the archive of the library. Until then, the cards of the question say that it is in the archive, and its schedule and alerts are paused.",
    );
    fireEvent.click(within(mixed).getByRole("button", { name: "Delete items" }));
    expect(await screen.findByText("2 items are in the archive now.")).toBeDefined();
    fireEvent.click(screen.getByRole("link", { name: "Archive" }));
    await table("Archive");
    const board = await ask("Delete permanently", "Old board");
    expect(
      within(board).getByText(
        "This cannot be undone. The reports and the public links of the dashboard are deleted too.",
      ),
    ).toBeDefined();
    press("Cancel");
    const questions = await (async () => {
      fireEvent.click(screen.getByRole("checkbox", { name: "Choose Old board" }));
      return ask("Delete permanently", "Old numbers", "Older numbers");
    })();
    expect(within(questions).getByRole("heading").textContent).toBe("Delete 2 questions?");
    expect(questions.textContent).toContain(
      "say that they are gone. Their schedules and all alerts on them are deleted too.",
    );
    fireEvent.click(within(questions).getByRole("button", { name: "Delete questions" }));
    expect(await screen.findByText("2 questions were deleted permanently.")).toBeDefined();
  });

  it("asks what happens to a private question whose dashboard was shared meanwhile", async () => {
    refuse["/api/library/restore"] = {
      status: 409,
      code: "restored_question_private",
      message: "Old numbers is private, and the dashboard Sales was shared meanwhile.",
    };
    open("/library?view=archive");
    await table("Archive");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Old numbers" }));
    press("Restore");
    const dialog = within(await screen.findByRole("alertdialog", { name: "Restore Old numbers?" }));
    expect(dialog.getByText(/the dashboard Sales was shared meanwhile/)).toBeDefined();
    expect(dialog.getByRole<HTMLInputElement>("radio", { name: /^Keep it private/ }).checked).toBe(true);
    fireEvent.click(dialog.getByRole("radio", { name: /^Share it/ }));
    refuse = {};
    fireEvent.click(dialog.getByRole("button", { name: "Restore" }));
    expect(await screen.findByText("Old numbers is back.")).toBeDefined();
    expect(requests[1]?.body).toEqual({ items: [{ kind: "question", id: id(9) }], private_questions: "share" });
    await waitFor(() => {
      expect(screen.queryByRole("alertdialog")).toBeNull();
    });
  });

  it("gets several items at once, and gives them back", async () => {
    open("/library?view=mine");
    await table("Mine");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Orders" }));
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Overview" }));
    press("Delete");
    fireEvent.click(await screen.findByRole("button", { name: "Delete items" }));
    await waitFor(() => {
      expect(requests).toEqual([
        {
          method: "POST",
          path: "/api/library/archive",
          body: {
            items: [
              { kind: "question", id: id(6) },
              { kind: "dashboard", id: id(4) },
            ],
          },
        },
      ]);
    });
    fireEvent.click(screen.getByRole("link", { name: "Archive" }));
    await table("Archive");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Old numbers" }));
    press("Restore");
    expect(await screen.findByText("Old numbers is back.")).toBeDefined();
    expect(requests[1]).toEqual({
      method: "POST",
      path: "/api/library/restore",
      body: { items: [{ kind: "question", id: id(9) }] },
    });
  });

  it("is where something is deleted permanently", async () => {
    open("/library?view=archive");
    await table("Archive");
    fireEvent.click(screen.getByRole("checkbox", { name: "Choose Old numbers" }));
    press("Delete permanently");
    expect((await screen.findByRole("alertdialog")).textContent).toContain("This cannot be undone.");
    press("Delete question");
    await waitFor(() => {
      expect(requests).toEqual([
        { method: "POST", path: "/api/library/delete", body: { items: [{ kind: "question", id: id(9) }] } },
      ]);
    });
  });
});

it("says of a dashboard which reports stop with it", async () => {
  open("/dashboards");
  await table("Dashboards");
  press("Actions for Overview");
  press("Details", "menuitem");
  const dialog = within(await screen.findByRole("dialog", { name: "Overview" }));
  expect((await dialog.findByText("Reports")).nextElementSibling?.textContent).toBe("Weekly");
  expect(dialog.getByText("Public links").nextElementSibling?.textContent).toMatch(/^2/);
  fireEvent.click(dialog.getByRole("button", { name: "Close" }));
  press("Actions for Overview");
  press("Delete", "menuitem");
  expect((await screen.findByRole("alertdialog")).textContent).toContain(
    "the reports of the dashboard are not sent. Its public links stop at once",
  );
});

it("also shows what only the server can find, such as by its SQL", async () => {
  open("/questions?search=pallet_count");
  expect(names(await table("Questions"))).toEqual(["Pallets"]);
});

describe("a question in the library", () => {
  it("says whose it is, who changed it and where it is used", async () => {
    open("/questions");
    await table("Questions");
    press("Actions for Orders");
    press("Details", "menuitem");
    const dialog = within(await screen.findByRole("dialog", { name: "Orders" }));
    expect(await dialog.findByRole("link", { name: "Overview" })).toBeDefined();
    expect(dialog.getByText("Last change").nextElementSibling?.textContent).toMatch(/ by Bo with a token$/);
    expect(dialog.getByText("Sales")).toBeDefined();
    expect(dialog.getByText("Alerts").nextElementSibling?.textContent).toBe("No orders");
    expect(dialog.getByText("List of filters").nextElementSibling?.textContent).toBe("Town on Rome");
    expect(dialog.getByRole("link", { name: "Rome" }).getAttribute("href")).toBe(`/dashboards/${id(5)}`);
    expect(dialog.getByText("Read by").nextElementSibling?.textContent).toBe("Average order");
    expect(dialog.getByText("Opened by a click on").nextElementSibling?.textContent).toBe("Draft");
  });

  it("names what depends on it before it goes to the archive, and comes back from the message", async () => {
    const { router } = open("/questions");
    await table("Questions");
    press("Actions for Orders");
    press("Delete", "menuitem");
    const dialog = within(await screen.findByRole("alertdialog"));
    await dialog.findByText("This depends on it:");
    expect(dialog.getAllByRole("listitem").map(({ textContent }) => textContent)).toEqual([
      "Dashboard: Overview",
      "Question that reads it: Average order",
      "Filter that has its list from it: Town on Rome",
      "Dashboard where a click opens it: Draft",
      "Alert: No orders",
    ]);
    fireEvent.click(dialog.getByRole("button", { name: "Delete question" }));
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(await screen.findByRole("button", { name: "Open" })).toBeDefined();
    expect(requests).toEqual([
      { method: "DELETE", path: `/api/questions/${id(6)}`, body: undefined },
      { method: "POST", path: "/api/library/restore", body: { items: [{ kind: "question", id: id(6) }] } },
    ]);
    press("Open");
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(`/questions/${id(6)}`);
    });
  });

  it("says where it is if it cannot come back at once", async () => {
    refuse = {
      "/api/library/restore": { status: 409, code: "restored_question_private", message: "It was shared meanwhile." },
    };
    open("/dashboards");
    await table("Dashboards");
    press("Actions for Overview");
    press("Delete", "menuitem");
    const dialog = within(await screen.findByRole("alertdialog"));
    expect(await dialog.findByText("Report: Weekly")).toBeDefined();
    expect(dialog.getByText("2 public links")).toBeDefined();
    fireEvent.click(dialog.getByRole("button", { name: "Delete dashboard" }));
    fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
    expect(await screen.findByText(/It was shared meanwhile. It is still in the archive of the library/)).toBeDefined();
  });

  it("is duplicated beside the original", async () => {
    const { router } = open("/questions");
    await table("Questions");
    press("Actions for Orders");
    press("Duplicate", "menuitem");
    await waitFor(() => {
      expect(router.state.location.pathname).toBe(`/questions/${id(8)}`);
    });
    expect(requests[0]?.body).toMatchObject({
      name: "Orders (copy)",
      folder_id: sales,
      tags: ["daily"],
      sql: "select 1 as n",
    });
    expect(requests[0]?.body).not.toHaveProperty("version");
  });

  it("can be a favourite of viewers too, who cannot change it", async () => {
    role = "viewer";
    open("/questions");
    await table("Questions");
    press("Actions for Orders");
    expect(screen.queryByRole("menuitem", { name: "Move to a folder" })).toBeNull();
    press("Add to favourites", "menuitem");
    await waitFor(() => {
      expect(requests).toEqual([
        { method: "POST", path: "/api/library/favourite", body: { kind: "question", id: id(6), favourite: true } },
      ]);
    });
  });
});

it("shows what was opened last, in that order", async () => {
  localStorage.setItem("plotgres.recent.u1", `questions/${id(8)} dashboards/${id(5)}`);
  open("/library?view=recent");
  expect(names(await table("Recent"))).toEqual(["Pallets", "Rome"]);
});

describe("tags", () => {
  it("are chosen in the address, any number of them", () => {
    const address = withFacet(new URLSearchParams("search=a"), "tag", "one");
    expect(withFacet(new URLSearchParams(address), "tag", "two")).toBe("search=a&tag=one&tag=two");
    expect(withFacet(new URLSearchParams("tag=one&tag=two"), "tag", "one", true)).toBe("tag=two");
  });

  it("are added to a new dashboard while typing, with its folder", async () => {
    localStorage.setItem("plotgres.folder.u1", italy);
    open("/dashboards");
    await table("Dashboards");
    press("New dashboard");
    fireEvent.input(await screen.findByLabelText("Name"), { target: { value: "Sales" } });
    const field = screen.getByLabelText(/^Tags/);
    fireEvent.change(field, { target: { value: "Money," } });
    fireEvent.change(field, { target: { value: "Weekly" } });
    expect(screen.getByRole("button", { name: "Remove the tag money" })).toBeDefined();
    press("Create dashboard");
    await waitFor(() => {
      expect(requests[0]?.body).toMatchObject({ folder_id: italy, tags: ["money", "weekly"] });
    });
  });

  it("that are removed count as entered before the dialog closes", async () => {
    render(
      <SessionContext value={testSession()}>
        <Dialog open title="Rename" onClose={() => undefined}>
          <TagsField defaultValue={["daily", "money"]} />
        </Dialog>
      </SessionContext>,
    );
    const dialog = screen.getByRole("dialog", { name: "Rename" });
    fireEvent.click(within(dialog).getByRole("button", { name: "Remove the tag daily" }));
    fireEvent.pointerDown(dialog, { clientX: 5, clientY: 5 });
    fireEvent.click(dialog, { clientX: 5, clientY: 5 });
    expect(await screen.findByRole("alertdialog", { name: "Close without saving?" })).toBeDefined();
  });

  it("become one only after the administrator pressed again", async () => {
    refuse["/api/tags/rename"] = { status: 409, code: "tag_exists", message: "There is already a tag with this name." };
    open("/library");
    await table("Library");
    press("More for the library");
    press("Rename or merge a tag", "menuitem");
    fireEvent.change(await screen.findByLabelText("Tag"), { target: { value: "daily" } });
    fireEvent.change(screen.getByLabelText("New name"), { target: { value: "Money" } });
    press("Rename");
    const merge = await screen.findByRole("button", { name: "Merge the two tags" });
    refuse = {};
    await act(async () => {
      fireEvent.click(merge);
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(requests.map(({ body }) => body)).toEqual([
        { from: "daily", to: "money", merge: false },
        { from: "daily", to: "money", merge: true },
      ]);
    });
  });
});

it("finds folders and what is in them with Go to", async () => {
  const { router } = open("/dashboards");
  await table("Dashboards");
  fireEvent.keyDown(document.body, { key: "k", ctrlKey: true });
  const field = await screen.findByRole("combobox", { name: "Go to" });
  fireEvent.input(field, { target: { value: "italy" } });
  expect(screen.getAllByRole("option").map(({ textContent }) => textContent)).toEqual([
    "Sales / ItalyFolder",
    "RomeDashboard in Sales / Italy",
  ]);
  fireEvent.keyDown(field, { key: "Enter" });
  await waitFor(() => {
    expect(router.state.location.pathname + router.state.location.search).toBe(`/library?folder=${italy}`);
  });
});
