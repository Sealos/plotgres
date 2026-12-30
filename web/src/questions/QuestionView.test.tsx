import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";

import type { Question } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, sourceLine, testQuestion, testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { QuestionView } from "./QuestionView";
import { tableVisualization } from "./visualization";

const session = testSession();
const onNewer = vi.fn();
const page = (question: Question, address = "/questions/q1") => (
  <MemoryRouter initialEntries={[address]}>
    <ToastProvider>
      <SessionContext value={session}>
        <QuestionView question={question} onNewer={onNewer} />
      </SessionContext>
    </ToastProvider>
  </MemoryRouter>
);
/** A new object each time, as if it had been loaded again. */
const question = () =>
  testQuestion({
    access: "view",
    parameters: [{ name: "most", label: "Most", type: "integer", default_value: "2", required: true }],
  });
const route = "POST /api/questions/q1/run";
const start = () => serve({ [route]: () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]) });
const type = (value: string) => {
  fireEvent.change(screen.getByLabelText(/^Most/), { target: { value } });
};
const old = "Rows of earlier values";

it("runs with the values on the screen when the question is loaded again", async () => {
  const { sent } = start();
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  type("5");
  fireEvent.click(screen.getByRole("button", { name: "Run" }));
  await screen.findByText(/^1 row in/);
  rerender(page(question()));
  await waitFor(() => {
    expect(sent(route)).toHaveLength(3);
  });
  expect(sent(route)).toEqual([{ values: { most: "2" } }, { values: { most: "5" } }, { values: { most: "5" } }]);
});

it("starts with the values in the address, such as those of a dashboard", async () => {
  const { sent } = start();
  render(page(question(), "/questions/q1?most=7&other=1"));
  await screen.findByText(/^1 row in/);
  expect(sent(route)).toEqual([{ values: { most: "7" } }]);
  expect(screen.getByLabelText<HTMLInputElement>(/^Most/).value).toBe("7");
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
  rerender(
    page({ ...question(), version: 4, parameters: most === undefined ? [] : [{ ...most, default_value: null }] }),
  );
  expect(screen.getByText("Rows of an earlier query")).toBeDefined();
});

it("shows what a newer version answered only together with that version, and does not run it twice", async () => {
  const { sent } = serve({
    [route]: () => ndjson([sourceLine(4, "c2"), columnsLine(["n", "integer"]), ["1"], lastLine]),
  });
  onNewer.mockClear();
  const { rerender } = render(page(question()));
  await waitFor(() => {
    expect(onNewer).toHaveBeenCalledOnce();
  });
  // Another connection, so not even marked.
  expect(await screen.findByText("No result yet")).toBeDefined();
  rerender(page({ ...question(), name: "February", version: 4, connection: { id: "c2", name: "Support" } }));
  expect(await screen.findByText(/^1 row in/)).toBeDefined();
  expect(screen.queryByText("Rows of an earlier query")).toBeNull();
  expect(screen.getByText("Support")).toBeDefined();
  expect(sent(route)).toHaveLength(1);
  expect(onNewer).toHaveBeenCalledOnce();
});

it("loads a question again whose parameters changed, but only once", async () => {
  const { routes, sent } = start();
  onNewer.mockClear();
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  const answered = routes[route];
  routes[route] = () =>
    Response.json({ error: { code: "unknown_parameter", message: "There is no parameter most." } }, { status: 422 });
  fireEvent.click(screen.getByRole("button", { name: "Run" }));
  await waitFor(() => {
    expect(onNewer).toHaveBeenCalledOnce();
  });
  // The same version again, so asking for it once more would not end.
  rerender(page(question()));
  await waitFor(() => {
    expect(sent(route)).toHaveLength(3);
  });
  await screen.findByText("There is no parameter most.");
  expect(onNewer).toHaveBeenCalledOnce();
  if (answered !== undefined) {
    routes[route] = answered;
  }
  rerender(page({ ...question(), version: 4, parameters: [] }));
  expect(await screen.findByText(/^1 row in/)).toBeDefined();
  expect(sent(route)[3]).toEqual({ values: {} });
  // The refusal was about the version before.
  expect(onNewer).toHaveBeenCalledOnce();
});

it("runs a newer version again if it has a parameter that was not sent", async () => {
  const { sent } = serve({
    [route]: () =>
      ndjson([sourceLine(4), columnsLine(["day", "date"], ["n", "integer"]), ["2026-01-01", "1"], lastLine]),
  });
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  const region = { name: "region", label: "Region", type: "text" as const, default_value: "EU", required: true };
  rerender(page({ ...question(), version: 4, parameters: [...question().parameters, region] }));
  await waitFor(() => {
    expect(sent(route)).toHaveLength(2);
  });
  expect(sent(route)[1]).toMatchObject({ values: { region: "EU" } });
  await screen.findByText(/^1 row in/);
  expect(screen.queryByText(old)).toBeNull();
  fireEvent.change(screen.getByLabelText(/^Region/), { target: { value: "US" } });
  expect(screen.getByText(old)).toBeDefined();
});

it("shows a newer version as its author does, without running values that are only typed", async () => {
  const { sent } = serve({
    [route]: () =>
      ndjson([sourceLine(4), columnsLine(["day", "date"], ["n", "integer"]), ["2026-01-01", "1"], lastLine]),
  });
  const { rerender } = render(page(question()));
  await screen.findByText(/^1 row in/);
  type("7");
  const visualization = {
    ...tableVisualization,
    type: "bar" as const,
    x_column: "day",
    series: [{ column: "n", label: "", color: null }],
  };
  rerender(page({ ...question(), version: 4, visualization }));
  expect(screen.getByRole("tab", { name: "Chart" }).getAttribute("aria-selected")).toBe("true");
  expect(screen.getByText(old)).toBeDefined();
  expect(sent(route)).toHaveLength(1);
});
