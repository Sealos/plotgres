import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it } from "vitest";

import type { Question } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { QuestionView } from "./QuestionView";

const session = testSession();
const page = (question: Question) => (
  <ToastProvider>
    <SessionContext value={session}><QuestionView question={question} /></SessionContext>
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
