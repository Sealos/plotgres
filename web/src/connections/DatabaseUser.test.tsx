import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { ToastProvider } from "../ui";
import { testConnection } from "../test/connection";
import { DatabaseUser } from "./DatabaseUser";
import type { Right, RightsAnswer } from "./rights";

afterEach(cleanup);

const right = (changes: Partial<Right>): Right => ({
  kind: "table",
  can: ["INSERT", "DELETE"],
  objects: ["public.orders"],
  count: 1,
  source: "itself",
  group: null,
  run_as: "shop_owner",
  sql: 'REVOKE INSERT, DELETE ON TABLE public.orders FROM "reader";',
  group_sql: null,
  ...changes,
});

function show(changes: Partial<RightsAnswer>) {
  const answer: RightsAnswer = { role: "reader", rights: [], cut: false, refusal: null, warnings: [], ...changes };
  const server = serve({ "POST /api/connections/c1/rights": () => Response.json(answer) });
  render(
    <SessionContext value={testSession()}>
      <ToastProvider>
        <DatabaseUser connection={testConnection()} onLooked={() => undefined} />
      </ToastProvider>
    </SessionContext>,
  );
  return server;
}

it("says where each right comes from, with the SQL for exactly that", async () => {
  show({
    rights: [
      right({}),
      right({
        can: ["UPDATE"],
        source: "group",
        group: "staff",
        count: 25,
        sql: 'REVOKE "staff" FROM "reader";',
        group_sql: 'REVOKE UPDATE ON TABLE public.orders FROM "staff";',
      }),
      right({
        kind: "schema",
        can: ["CREATE"],
        objects: ["public"],
        source: "public",
        sql: "REVOKE CREATE ON SCHEMA public FROM PUBLIC;",
      }),
    ],
  });
  const own = await screen.findByRole("region", { name: "More than reading" });
  const [first, second] = within(own).getAllByRole("listitem");
  expect(first?.textContent).toContain("Add rows and delete rows");
  expect(first?.textContent).toContain("It was given to reader itself.");
  expect(second?.textContent).toContain("and 24 more");
  expect(second?.textContent).toContain(
    "It comes from the group staff, which reader belongs to. Taking it from reader alone changes nothing.",
  );
  expect(within(own).getByLabelText<HTMLTextAreaElement>("Either take the user out of the group").value).toBe(
    'REVOKE "staff" FROM "reader";',
  );
  expect(within(own).getByLabelText<HTMLTextAreaElement>("Or revoke it for everyone in the group").value).toBe(
    'REVOKE UPDATE ON TABLE public.orders FROM "staff";',
  );
  const all = screen.getByRole("region", { name: "What every role may do" });
  expect(all.textContent).toContain("Every role has it, through PUBLIC.");
  fireEvent.click(within(all).getByText(/^SQL to revoke it/));
  expect(within(all).getByLabelText<HTMLTextAreaElement>("SQL").value).toBe(
    "REVOKE CREATE ON SCHEMA public FROM PUBLIC;",
  );
  expect(all.textContent).toContain("shop_owner or a superuser has to run it.");
});

it("says that a user can only read, and looks again", async () => {
  const { sent } = show({});
  expect(await screen.findByText("Nothing. This user can only read.")).toBeDefined();
  expect(screen.queryByRole("region", { name: "What every role may do" })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Look again" }));
  await waitFor(() => {
    expect(sent("POST /api/connections/c1/rights")).toHaveLength(2);
  });
});

it("says why a connection is refused", async () => {
  show({
    refusal: "Role reader is a superuser.",
    rights: [
      right({
        kind: "attribute",
        can: ["SUPERUSER"],
        objects: [],
        count: 0,
        run_as: null,
        sql: 'ALTER ROLE "reader" NOSUPERUSER;',
      }),
    ],
  });
  expect(await screen.findByText("Role reader is a superuser.")).toBeDefined();
  expect(screen.getByText("A superuser has to run it.")).toBeDefined();
});
