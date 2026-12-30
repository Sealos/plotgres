import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import type { Choices } from "../sql/choices";
import { testSession } from "../test/api";
import { ListSettings } from "./ListSettings";

vi.mock("../api/useResource", () => ({ useResource: () => ({ reload: vi.fn() }) }));
vi.mock("../app/connections", () => ({ useConnections: () => ({}) }));
vi.mock("../connections/useSchema", () => ({ useSchema: () => ({}) }));

it.each([
  [
    { from: "question", question_id: "q" },
    undefined,
    /refused, and people who cannot see that question have only the default\./,
  ],
  [
    { from: "column", connection_id: "c" },
    undefined,
    /refused, and people without access to that connection have only the default\./,
  ],
  [{ from: "column" }, "c", /Every other value is refused\. Without this, people can also type one\.$/],
  [{ from: "values" }, undefined, /Every other value is refused\. Without this, people can also type one\.$/],
] satisfies [Choices, string | undefined, RegExp][])(
  "says for whom a list with nothing else leaves only the default: %j",
  (choices, connectionId, hint) => {
    render(
      <SessionContext value={testSession()}>
        <ListSettings
          parameter={{ name: "city", choices }}
          others={[]}
          {...(connectionId === undefined ? {} : { connectionId })}
          onChange={vi.fn()}
        />
      </SessionContext>,
    );
    expect(screen.getByRole("checkbox", { name: /^Only values of this list/ }).closest("div")?.textContent).toMatch(
      hint,
    );
  },
);
