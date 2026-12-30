import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import { resultFromColumns } from "../results/resultSet";
import { conditionFor, MissingValues } from "./MissingValues";

const since = { name: "since", label: "Since", type: "date" as const, defaultValue: null, required: false };
const nothing = resultFromColumns([{ name: "id", type: "integer" }], [[]]);
const show = (sql: string | undefined) => {
  const { container, unmount } = render(
    <MissingValues declarations={[since]} sql={sql} values={{ since: null }} result={nothing} />,
  );
  const text = container.textContent;
  unmount();
  return text;
};

it("blames a missing value only where the query is known not to handle it", () => {
  expect(show("select id from orders where ordered_at >= {{since}}")).toContain(
    "“Since” has no value, so it is NULL. A comparison with NULL finds no rows",
  );
  expect(show("select id from orders where {{since}}::date is null or ordered_at >= {{since}}")).toBe("");
  // Whoever may not see the SQL reads no more than what is known.
  expect(show(undefined)).toBe("“Since” has no value. If the question needs one, that can be why nothing was found.");
  expect(screen.queryByRole("note")).toBeNull();
});

it("does not blame a value that only optional parts miss", () => {
  expect(show("select id from orders where paid [[ and ordered_at >= {{since}} ]]")).toBe("");
  expect(show("select id from orders where ordered_at < {{since}} [[ and ordered_at >= {{since}} ]]")).toContain(
    "“Since” has no value",
  );
});

it("knows periods and several values", () => {
  expect(show("select id from orders where {{since.start}}::date is null or ordered_at >= {{since.start}}")).toBe("");
  expect(show("select id from orders where {{since}}::date[] is null or ordered_at = any({{since}})")).toBe("");
  expect(show("select id from orders where ordered_at >= {{since.start}}")).toContain("“Since” has no value");
  expect(conditionFor({ ...since, type: "period" })).toBe(
    "[[ AND your_column >= {{since.start}} AND your_column < {{since.end}} ]]",
  );
  expect(conditionFor({ ...since, multiple: true })).toBe("[[ AND your_column = ANY({{since}}) ]]");
});
