import { render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { clearDrafts, draftNames, dropDraft, hasDrafts, readDraft, writeDraft } from "./drafts";
import { SessionContext } from "./session";
import { useKeepDraft } from "./useKeepDraft";

const session = testSession();
const Page = ({ draft }: { draft: object | undefined }) => {
  useKeepDraft("q1", draft);
  return null;
};
const page = (draft: object | undefined) => (
  <ToastProvider>
    <SessionContext value={session}>
      <Page draft={draft} />
    </SessionContext>
  </ToastProvider>
);
const full = () =>
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new DOMException("Full", "QuotaExceededError");
  });
/** Browsers ask before the page is left if the event is prevented. */
const asks = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }));

afterEach(() => {
  vi.restoreAllMocks();
  clearDrafts();
});

it("says so once when the browser cannot store a draft, and keeps it until the tab is closed", async () => {
  const { rerender, unmount } = render(page({ sql: "select 1" }));
  expect(asks()).toBe(false);
  const storage = full();
  rerender(page({ sql: "select 2" }));
  rerender(page({ sql: "select 3" }));
  expect(
    await screen.findAllByText(/^Your browser cannot store your unsaved changes/, { selector: "[popover] p" }),
  ).toHaveLength(1);
  expect(asks()).toBe(true);
  unmount();
  // Not the older one, which was stored.
  expect(readDraft("u1", "q1")).toEqual({ sql: "select 3" });
  expect([draftNames("u1"), hasDrafts(), sessionStorage.length]).toEqual([["q1"], true, 0]);

  storage.mockRestore();
  writeDraft("u1", "q1", { sql: "select 4" });
  expect([asks(), readDraft("u1", "q1")]).toEqual([false, { sql: "select 4" }]);
});

it("forgets what could not be stored when somebody else signs in", () => {
  full();
  writeDraft("u1", "q1", { sql: "select 1" });
  clearDrafts("u2");
  expect([readDraft("u1", "q1"), asks()]).toEqual([null, false]);
});

it("drops only the draft that was saved", () => {
  writeDraft("u1", "q1", { sql: "select 2" });
  dropDraft("u1", "q1", { sql: "select 1" });
  expect(readDraft("u1", "q1")).toEqual({ sql: "select 2" });
  dropDraft("u1", "q1", { sql: "select 2" });
  expect(readDraft("u1", "q1")).toBeNull();
});
