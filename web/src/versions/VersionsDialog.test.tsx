import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { tableVisualization } from "../questions/visualization";
import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { questionVersions } from "./kinds";
import type { QuestionContent, Version } from "./types";
import { VersionsDialog } from "./VersionsDialog";

const content = (sql: string, name = "Orders"): QuestionContent => ({
  name,
  description: "",
  kind: "sql",
  connection_id: "c1",
  connection: { id: "c1", name: "Shop" },
  sql,
  parameters: [],
  visualization: tableVisualization,
  tags: [],
});
const version = (
  number: number,
  sql: string,
  more: Partial<Version<QuestionContent>> = {},
): Version<QuestionContent> => ({
  version: number,
  saved_at: "2026-01-31T12:00:00Z",
  saved_by: { id: "u1", name: "Ada" },
  saved_with_token: false,
  restored_from: null,
  content: content(sql),
  ...more,
});

let versions: readonly Version<QuestionContent>[];
let page: { hidden: boolean; next_before: string | null };
let restored: () => Response;
let previewed: () => Response;
const requests: { route: string; body: unknown }[] = [];

beforeEach(() => {
  requests.length = 0;
  versions = [
    version(3, "select 3\nfrom t", { saved_with_token: true }),
    version(2, "select 2\nfrom t", { restored_from: 1, saved_by: null }),
    version(1, "select 1\nfrom t"),
  ];
  page = { hidden: false, next_before: null };
  restored = () => Response.json({ version: 4 });
  previewed = () => Response.json({ left_out: [], ends: [], outside: [] });
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, { method = "GET", body }: RequestInit = {}) => {
      requests.push({ route: `${method} ${path}`, body: typeof body === "string" ? JSON.parse(body) : undefined });
      return Promise.resolve(
        method === "POST"
          ? typeof body === "string" && body.includes("preview")
            ? previewed()
            : restored()
          : Response.json({ versions, ...page }),
      );
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
});

function open(blocked?: string) {
  const onRestored = vi.fn();
  render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <VersionsDialog
          open
          path="/api/questions/q1"
          name="Orders"
          kind={questionVersions}
          blocked={blocked}
          onClose={vi.fn()}
          onRestored={onRestored}
        />
      </SessionContext>
    </ToastProvider>,
  );
  return onRestored;
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
/** Presses the button once the server said what would happen. */
const confirm = async () => {
  await waitFor(() => {
    expect(screen.queryByText(/Looking at what/)).toBeNull();
  });
  press("Restore");
};
const items = async () =>
  within(await screen.findByRole("list", { name: "Versions" }))
    .getAllByText(/^Version \d$/)
    .map((heading) => heading.closest("li")?.textContent ?? "");

it("lists who saved what", async () => {
  open();
  const [third, second, first] = await items();
  expect(third).toMatch(/Version 3Now.* by Ada with a token.*SQL changed: 1 line added, 1 removed/);
  expect(second).toMatch(/Version 2.*, restored from version 1/);
  expect(second).not.toContain(" by ");
  expect(first).toContain("Created");
  expect(screen.queryByRole("button", { name: "Restore version 3" })).toBeNull();
  expect(screen.queryByText(/versions that you cannot see/)).toBeNull();
});

it("says what is missing in the list", async () => {
  versions = [version(5, "select 5"), version(2, "select 2")];
  page.hidden = true;
  open();
  const [fifth, second] = await items();
  expect(fifth).toContain("Since version 2:");
  expect(second).toContain("There is no earlier version to compare with");
  expect(screen.getByText(/versions that you cannot see/)).toBeDefined();
});

it("compares a version with what is there now, and with another one", async () => {
  open();
  await items();
  press("Compare version 1");
  expect(screen.getByRole("heading", { name: "From version 1 to version 3" })).toBeDefined();
  const lines = () => screen.getByRole("region", { name: "Changed lines of the SQL" }).textContent;
  expect(lines()).toBe("−Removed: select 1+Added: select 3 from t");
  fireEvent.change(screen.getByLabelText("Compare with"), { target: { value: "2" } });
  expect(lines()).toContain("Added: select 2");
  expect(document.activeElement?.textContent).toBe("All versions");
  press("All versions");
  expect(document.activeElement?.getAttribute("aria-label")).toBe("Compare version 1");
  // What is there now is compared with the one before.
  press("Compare version 3");
  expect(screen.getByRole("heading", { name: "From version 2 to version 3" })).toBeDefined();
  expect(screen.queryByRole("button", { name: "Restore version 3" })).toBeNull();
});

it("restores a version, and loads the list again", async () => {
  const onRestored = open();
  restored = () =>
    Response.json({ version: 4, left_out: ["A card that you cannot see."], ends: ["The filter City is removed."] });
  await items();
  previewed = () =>
    Response.json({
      left_out: ["A card that you cannot see."],
      ends: ["The public link to the card Zebra ends."],
      outside: ["This dashboard has a public link."],
    });
  press("Restore version 1");
  // Nobody confirms what they could not read.
  const dialog = within(screen.getByRole("alertdialog"));
  press("Restore");
  expect(requests.filter(({ route }) => route.startsWith("POST")).map(({ body }) => body)).toEqual([
    { version: 3, preview: true },
  ]);
  expect(await dialog.findByText("The public link to the card Zebra ends.")).toBeDefined();
  expect(dialog.getByText("This goes or stops:")).toBeDefined();
  expect(dialog.getByText("A card that you cannot see.")).toBeDefined();
  expect(dialog.getByText("This dashboard has a public link.")).toBeDefined();
  await confirm();
  await waitFor(() => {
    expect(onRestored).toHaveBeenCalledWith(expect.objectContaining({ version: 4 }));
  });
  expect(requests.filter(({ route }) => route.startsWith("POST"))).toEqual([
    { route: "POST /api/questions/q1/versions/1/restore", body: { version: 3, preview: true } },
    { route: "POST /api/questions/q1/versions/1/restore", body: { version: 3 } },
  ]);
  expect(requests.filter(({ route }) => route.startsWith("GET"))).toHaveLength(2);
  expect(screen.getByText("A card that you cannot see.")).toBeDefined();
  expect(screen.getByText("The filter City is removed.")).toBeDefined();
});

it("says why a version cannot be restored", async () => {
  const onRestored = open();
  await items();
  previewed = () =>
    Response.json(
      { error: { code: "invalid_definition", message: "The question that gives the list does not exist." } },
      { status: 422 },
    );
  press("Restore version 1");
  expect(await screen.findByText(/The question that gives the list does not exist/)).toBeDefined();
  // Somebody else was faster, so the list is not right any more.
  restored = () => Response.json({ error: { code: "version_conflict", message: "Changed." } }, { status: 409 });
  previewed = () => Response.json({ left_out: [], ends: [], outside: [] });
  press("Try again");
  versions = [version(4, "select 4"), ...versions];
  await confirm();
  expect(await screen.findByText("Version 4")).toBeDefined();
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(onRestored).not.toHaveBeenCalled();
});

it("restores nothing over unsaved changes", async () => {
  open("Save or discard your changes first.");
  await items();
  expect(screen.getByText("Save or discard your changes first.")).toBeDefined();
  expect(screen.queryByRole("button", { name: /^Restore/ })).toBeNull();
});
