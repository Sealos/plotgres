import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import { ndjson, testSession } from "../test/api";
import { type Handler, serve } from "../test/server";
import { ToastProvider } from "../ui";
import { SqlHelp } from "./SqlHelp";
import type { Sending, WantedHelp } from "./types";

beforeEach(() => {
  localStorage.clear();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const path = "POST /api/connections/c1/sql-help";
const receiver = { host: "models.example.com", model: "made-up" };
const sending = (changes: Partial<Sending> = {}): Sending => ({
  receiver,
  instructions: "The rules",
  message: "<schema>table public.orders</schema>",
  tables_sent: 2,
  tables_total: 2,
  left_out: [],
  ...changes,
});
const answered = (sql: string, text: string) => () =>
  ndjson([
    { state: "waiting" },
    { state: "waiting" },
    { answer: { sql, text }, sent: sending({ message: "What was sent before" }) },
  ]);

function open(wanted: WantedHelp, routes: Record<string, Handler> = {}) {
  const server = serve({ [`${path}/preview`]: () => Response.json(sending()), ...routes });
  const [onTake, onClose] = [vi.fn(), vi.fn()];
  render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <SqlHelp connectionId="c1" wanted={wanted} onTake={onTake} onClose={onClose} />
      </SessionContext>
    </ToastProvider>,
  );
  return { server, onTake, onClose };
}
const press = (name: string) => {
  fireEvent.click(screen.getByRole("button", { name }));
};
const describeIt = (text: string) => {
  fireEvent.change(screen.getByLabelText("What do you want to know?"), { target: { value: text } });
};

it("shows what is sent before the first time, and proposes SQL to take", async () => {
  const { server, onTake } = open(
    { kind: "describe", sql: "select 1\nfrom a" },
    { [path]: answered("select 2\nfrom a", "It has two.") },
  );
  expect(await screen.findByText("models.example.com")).toBeDefined();
  expect(document.body.textContent).toContain(
    "the SQL in the editor, and the names, types, keys and comments of all 2 tables. Rows, results and the values of parameters stay here.",
  );
  press("Read what is sent"); // Nothing was written yet.
  expect(server.sent(`${path}/preview`)).toHaveLength(1);
  describeIt(" Two of them ");
  press("Read what is sent");
  expect((await screen.findByRole("region", { name: "What is sent" })).textContent).toBe(
    "<schema>table public.orders</schema>",
  );
  expect(screen.getByText("The rules")).toBeDefined();
  expect(server.sent(`${path}/preview`)[1]).toEqual({
    kind: "describe",
    question: "Two of them",
    sql: "select 1\nfrom a",
  });
  expect(server.sent(path)).toEqual([]);

  // What was read is not what would be sent any more.
  describeIt("Three of them");
  expect(screen.queryByRole("region", { name: "What is sent" })).toBeNull();
  press("Read what is sent");
  await screen.findByRole("region", { name: "What is sent" });
  press("Send");
  expect(
    (await screen.findByRole("region", { name: "Changed lines of the Difference to your SQL" })).textContent,
  ).toContain("Added: select 2");
  expect(server.sent(path)).toEqual([
    { kind: "describe", question: "Three of them", sql: "select 1\nfrom a", receiver },
  ]);
  expect(screen.getByText(/The answer can be wrong/)).toBeDefined();
  press("Show what was sent");
  expect(screen.getByRole("region", { name: "What is sent" }).textContent).toContain("What was sent before");
  expect(onTake).not.toHaveBeenCalled();
  press("Use this SQL");
  expect(onTake).toHaveBeenCalledWith("select 2\nfrom a");
});

it("does not ask again, unless it goes to another model", async () => {
  localStorage.setItem("plotgres.sqlHelp.u1.c1", "models.example.com made-up");
  const wanted: WantedHelp = { kind: "correct", sql: "select a", error: { sqlstate: "42703", position: 8 } };
  const { server, onClose } = open(wanted, {
    [path]: () =>
      Response.json({ error: { code: "receiver_changed", message: "It would go to another model." } }, { status: 409 }),
  });
  await screen.findByRole("button", { name: "Show what is sent" });
  server.routes[`${path}/preview`] = () =>
    Response.json(sending({ receiver: { host: "other.example.com", model: "newer" } }));
  press("Send");
  expect(await screen.findByText("It would go to another model.")).toBeDefined();
  expect(await screen.findByText("other.example.com")).toBeDefined();
  expect(screen.getByRole("region", { name: "What is sent" })).toBeDefined();
  server.routes[path] = answered("", "There is no such column.");
  press("Send");
  expect(await screen.findByText("There is no such column.")).toBeDefined();
  expect(server.sent(path)).toEqual([
    { ...wanted, question: "", receiver },
    { ...wanted, question: "", receiver: { host: "other.example.com", model: "newer" } },
  ]);
  expect(screen.queryByRole("button", { name: "Use this SQL" })).toBeNull();
  fireEvent.click(screen.getAllByRole("button", { name: "Close" }).at(-1) ?? document.body);
  expect(onClose).toHaveBeenCalled();
});

it("shows links and pictures of an answer as text", async () => {
  const text =
    '![x](https://evil.example.com/?q=1) <img src="https://evil.example.com"> [here](javascript:alert(1)) https://evil.example.com';
  open({ kind: "explain", sql: "select 1" }, { [path]: answered("", text) });
  // The first time, there is nothing to write, so it is there at once.
  await screen.findByRole("region", { name: "What is sent" });
  press("Send");
  expect(await screen.findByText(text)).toBeDefined();
  expect(document.querySelector("img, a, iframe, script")).toBeNull();
});

it("stops, and says what failed", async () => {
  let signal: AbortSignal | undefined;
  const { server } = open({ kind: "explain", sql: "select 1" });
  await screen.findByRole("region", { name: "What is sent" });
  const answering = globalThis.fetch;
  vi.stubGlobal(
    "fetch",
    vi.fn((address: string, init: RequestInit = {}) => {
      if (address.endsWith("/sql-help")) {
        signal = init.signal ?? undefined;
        return new Promise((_, reject) => {
          signal?.addEventListener("abort", () => {
            reject(signal?.reason as Error);
          });
        });
      }
      return answering(address, init);
    }),
  );
  press("Send");
  expect(await screen.findByText("Waiting for the model. Nothing runs until it answers.")).toBeDefined();
  press("Stop");
  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Send" })).toBeDefined();
  });
  expect(signal?.aborted).toBe(true);
  expect(screen.queryByText("No help this time")).toBeNull();
  vi.stubGlobal("fetch", answering);
  server.routes[path] = () =>
    ndjson([
      { state: "waiting" },
      { error: { code: "sql_help_failed", message: "The model declined to answer this." } },
    ]);
  press("Send");
  expect(await screen.findByText("The model declined to answer this.")).toBeDefined();
});

it("says which tables are left out", async () => {
  open(
    { kind: "explain", sql: "select 1" },
    { [`${path}/preview`]: () => Response.json(sending({ tables_total: 6, left_out: ["public.a", "public.b"] })) },
  );
  expect(await screen.findByText("4 tables are left out")).toBeDefined();
  expect(screen.getByText("public.a, public.b and 2 more")).toBeDefined();
  expect(document.body.textContent).toContain("comments of 2 of 6 tables");
  expect(document.body.textContent).toContain("Tables that your text or SQL names come first");
});

it("tries again if the schema could not be read", async () => {
  const { server } = open(
    { kind: "describe", sql: "" },
    {
      [`${path}/preview`]: () =>
        Response.json({ error: { code: "query_timed_out", message: "Too slow." } }, { status: 422 }),
    },
  );
  expect(await screen.findByText("Too slow.")).toBeDefined();
  server.routes[`${path}/preview`] = () => Response.json(sending());
  press("Try again");
  expect(await screen.findByText("models.example.com")).toBeDefined();
  expect(screen.queryByText("Too slow.")).toBeNull();
});
