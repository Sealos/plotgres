import { expect, it } from "vitest";

import { ResultBuilder } from "../results/resultSet";
import type { ParameterDeclaration } from "../sql/parameters";
import { answerFor, outdatedBy } from "./answer";

const number = (name: string): ParameterDeclaration => ({
  name,
  label: "",
  type: "integer",
  defaultValue: "1",
  required: true,
});
const about = { connectionId: "a", query: "select {{x}}; select {{y}}", values: { x: "1" } };
const now = { connectionId: "a", query: about.query, declarations: [number("x"), number("y")], values: {} };

it.each([
  // Only one of the statements ran, so the other parameter does not matter.
  [undefined, { values: { y: "7" } }],
  ["values", { values: { x: "2" } }],
  ["query", { query: "select 2" }],
  ["connection", { connectionId: "b", query: "select 2" }],
])("tells that an answer is outdated by %s", (expected, changes) => {
  expect(outdatedBy(about, { ...now, ...changes })).toBe(expected);
});

it("shows no rows of another connection, but still that a query runs", () => {
  const result = new ResultBuilder([]).snapshot();
  const elsewhere = { ...now, connectionId: "b" };
  expect(answerFor({ about, execution: { state: "succeeded", result, duration: 1 } }, elsewhere).execution).toEqual({
    state: "idle",
  });
  expect(answerFor({ about, execution: { state: "running", startedAt: 5, result } }, elsewhere).execution).toEqual({
    state: "running",
    startedAt: 5,
  });
});
