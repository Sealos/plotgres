import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Question } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { QuestionView } from "./QuestionView";

const session = testSession();
const onNewer = vi.fn();
const page = (question: Question) => (
  <ToastProvider>
    <SessionContext value={session}><QuestionView question={question} onNewer={onNewer} /></SessionContext>
  </ToastProvider>
);
/** A new object each time, as if it had been loaded again. */
const question = () =>
  testQuestion({
    access: "view",
    parameters: [{ name: "most", label: "Most", type: "integer", default_value: "2", required: true }],
  });
const route = "POST /api/questions/q1/run";
const start = () => serve({ [route]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]) });
const type = (value: string) => { fireEvent.change(screen.getByLabelText(/^Most/), { target: { value } }); };
const old = "Rows of earlier values";

it("runs with the values on the screen when the question is loaded again", async () => {
  const { sent } = start();
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  type("5");
  fireEvent.click(screen.getByRole("button", { name: "Run" }));
  await screen.findByText(/^1 row in/);
  rerender(page(question()));
  await waitFor(() => { expect(sent(route)).toHaveLength(3); });
  expect(sent(route)).toEqual([{ values: { most: "2" } }, { values: { most: "5" } }, { values: { most: "5" } }]);
});

it("marks rows that belong to other values than those on the screen", async () => {
  const { sent } = start();
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  expect(screen.queryByText(old)).toBeNull();
  type("7");
  expect(screen.getByText(old)).toBeDefined();
  // The default is what ran.
  type("2");
  expect(screen.queryByText(old)).toBeNull();

  // A value that cannot be sent leaves the old rows.
  type("x");
  rerender(page(question()));
  expect(screen.getByText(old)).toBeDefined();
  expect(sent(route)).toHaveLength(1);
});

it("marks rows of an earlier version that cannot run again yet", async () => {
  start();
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  const [most] = question().parameters;
  rerender(page({ ...question(), version: 4, parameters: most === undefined ? [] : [{ ...most, default_value: null }] }));
  expect(screen.getByText("Rows of an earlier query")).toBeDefined();
});

it("shows what a newer version answered only together with that version, and does not run it twice", async () => {
  const { sent } = serve({ [route]: () => ndjson([sourceLine(4, "c2"), columnsLine(["n", "integer"]), ["1"], lastLine]) });
  onNewer.mockClear();
  const { rerender } = render(page(question()));
  await waitFor(() => { expect(onNewer).toHaveBeenCalledOnce(); });
  // Another connection, so not even marked.
  expect(await screen.findByText("No result yet")).toBeDefined();
  rerender(page({ ...question(), name: "February", version: 4, connection: { id: "c2", name: "Support" } }));
  expect(await screen.findByText(/^1 row in/)).toBeDefined();
  expect(screen.queryByText("Rows of an earlier query")).toBeNull();
  expect(screen.getByText("Support")).toBeDefined();
  expect(sent(route)).toHaveLength(1);
  expect(onNewer).toHaveBeenCalledOnce();
});
