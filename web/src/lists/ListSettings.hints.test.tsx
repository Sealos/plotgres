import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Choices } from "../sql/choices";
import { ListSettings } from "./ListSettings";

vi.mock("../api/useResource", () => ({ useResource: () => ({}) }));
vi.mock("../app/connections", () => ({ useConnections: () => ({}) }));
vi.mock("../connections/useSchema", () => ({ useSchema: () => ({}) }));

it.each([
  [{ from: "question", question_id: "q" }, undefined, /People who cannot see that question then have only the default\.$/],
  [{ from: "column", connection_id: "c" }, undefined, /People without access to that connection then have only the default\.$/],
  [{ from: "column" }, "c", /people can also type one\.$/],
  [{ from: "values" }, undefined, /people can also type one\.$/],
] satisfies [Choices, string | undefined, RegExp][])("says for whom a list with nothing else leaves only the default: %j", (choices, connectionId, hint) => {
  render(<ListSettings parameter={{ name: "city", choices }} others={[]} {...(connectionId === undefined ? {} : { connectionId })} onChange={vi.fn()} />);
  expect(screen.getByRole("checkbox", { name: /^Only values of this list/ }).closest("div")?.textContent).toMatch(hint);
});
