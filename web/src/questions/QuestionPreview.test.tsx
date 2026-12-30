import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";

import type { Question, QuestionSummary } from "../api/types";
import { SessionContext } from "../session/session";
import { testQuestion, testSession } from "../test/api";
import { QuestionPreview } from "./QuestionPreview";

const summary: QuestionSummary = {
  id: "q1",
  name: "Orders",
  description: "Without tax",
  connection: { id: "c1", name: "Shop" },
  access: "sql",
  kind: "sql",
  visualization_type: "bar",
  created_by: { id: "u1", name: "Ada" },
  folder_id: "00000000-0000-4000-8000-000000000001",
  owner: { id: "u1", name: "Ada" },
  tags: [],
  updated_at: "2026-01-31T12:00:00Z",
};

async function show(question: Question) {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(Response.json(question))),
  );
  render(
    <SessionContext value={testSession()}>
      <MemoryRouter>
        <QuestionPreview question={summary} />
      </MemoryRouter>
    </SessionContext>,
  );
  await screen.findByText("Asks for");
}
const parameters: Question["parameters"] = [
  { name: "since", label: "First day", type: "date", default_value: null, required: true },
];

it("says what a question is and shows its SQL as text", async () => {
  await show(testQuestion({ sql: "select '<b>x</b>' -- all\nfrom orders", parameters }));
  expect(screen.getByRole("heading", { name: "Orders" })).toBeDefined();
  expect(screen.getByText("Shop")).toBeDefined();
  expect(screen.getByText("First day")).toBeDefined();
  expect(screen.getByLabelText("SQL").textContent).toBe("select '<b>x</b>' -- all\nfrom orders");
  expect(screen.getByRole("link", { name: "Open question" }).getAttribute("href")).toBe("/questions/q1");
});

it("has no place for SQL if this person may not see it", async () => {
  const { sql, ...question } = testQuestion({ parameters });
  expect(sql).toBeDefined();
  await show(question);
  expect(screen.queryByText("SQL")).toBeNull();
});

it("shows the steps of a question that was built", async () => {
  await show({
    ...testQuestion({ kind: "builder", parameters }),
    definition: {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ aggregate: "count" }, { alias: "orders", column: "country" }],
      sorts: [{ column: 0, descending: true }],
    },
  });
  expect(
    screen
      .getAllByRole("definition")
      .map(({ textContent }) => textContent)
      .slice(3),
  ).toEqual(["orders", "Number of rows", "country", "Number of rows, descending"]);
  expect(screen.queryByText("SQL")).toBeNull();
});
