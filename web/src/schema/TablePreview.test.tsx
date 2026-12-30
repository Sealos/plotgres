import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import type { CatalogTable } from "../sql/catalog";
import { columnsLine, lastLine, ndjson, testSession } from "../test/api";
import { ToastProvider } from "../ui";
import { useTablePreview } from "./TablePreview";

const requests: { path: string; body: unknown; signal: AbortSignal }[] = [];
let answer: (signal: AbortSignal) => Response;

beforeEach(() => {
  requests.length = 0;
  vi.stubGlobal(
    "fetch",
    vi.fn((path: string, { body, signal }: { body: string; signal: AbortSignal }) => {
      requests.push({ path, body: JSON.parse(body) as unknown, signal });
      return Promise.resolve(answer(signal));
    }),
  );
});
afterEach(() => {
  vi.unstubAllGlobals();
});

const table = (kind: CatalogTable["kind"]): CatalogTable => ({ name: 'Größe "x"', kind, columns: [] });

function Page({ of }: { of: CatalogTable }) {
  const { onPreview, preview } = useTablePreview("c1");
  return (
    <>
      <button
        type="button"
        onClick={() => {
          onPreview?.("My data", of);
        }}
      >
        Open
      </button>
      {preview}
    </>
  );
}

function open(of: CatalogTable) {
  const page = render(
    <ToastProvider>
      <SessionContext value={testSession()}>
        <Page of={of} />
      </SessionContext>
    </ToastProvider>,
  );
  fireEvent.click(screen.getByRole("button", { name: "Open" }));
  return page;
}

const failure = (sqlstate: string) => ({
  row_count: 0,
  duration_ms: 1,
  truncated: false,
  error: { code: "sql_error", message: "PostgreSQL says no.", sqlstate },
});

it("asks for the rows of the table as it is called, once", async () => {
  answer = () => ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]);
  open(table("view"));
  expect(await screen.findByText("1 row of this view in My data, in no particular order.")).toBeDefined();
  expect(requests.map(({ path, body }) => ({ path, body }))).toEqual([
    { path: "/api/connections/c1/preview", body: { schema: "My data", table: 'Größe "x"' } },
  ]);
  expect(await screen.findByRole("grid", { name: 'Rows of Größe "x"' })).toBeDefined();
});

it("stops the query when it is closed or cancelled", async () => {
  // It has no rows until it is stopped, as fetch does it.
  answer = (signal) =>
    new Response(
      new ReadableStream({
        start: (controller) => {
          signal.addEventListener("abort", () => {
            controller.error(signal.reason);
          });
        },
      }),
    );
  open(table("table"));
  await waitFor(() => {
    expect(requests).toHaveLength(1);
  });
  fireEvent.click(screen.getByRole("button", { name: "Close" }));
  expect(requests[0]?.signal.aborted).toBe(true);

  fireEvent.click(screen.getByRole("button", { name: "Open" }));
  await waitFor(() => {
    expect(requests).toHaveLength(2);
  });
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  expect(requests[1]?.signal.aborted).toBe(true);
  expect(await screen.findByText("The query was stopped before it finished.")).toBeDefined();
  answer = () => ndjson([columnsLine(["n", "integer"]), { ...lastLine, row_count: 0 }]);
  fireEvent.click(screen.getByRole("button", { name: "Refresh" }));
  expect(await screen.findByText("This table in My data has no rows that the connection can read.")).toBeDefined();
});

it("does not call a table empty whose rows are too large", async () => {
  answer = () =>
    ndjson([
      columnsLine(["n", "bytea"]),
      { row_count: 0, duration_ms: 1, truncated: true, truncation_reason: "row_too_large" },
    ]);
  const { unmount } = open(table("table"));
  expect(
    await screen.findByText("The first row of this table in My data is larger than the connection allows."),
  ).toBeDefined();
  unmount();
  answer = () => ndjson([columnsLine(["n", "integer"]), ["1"], { ...lastLine, truncated: true }]);
  open(table("table"));
  expect(
    await screen.findByText(/^1 row of this table .* The limits of the connection allow no more\.$/),
  ).toBeDefined();
});

it("explains a materialized view that was never filled, and no other failure", async () => {
  answer = () => ndjson([{ error: { code: "view_not_filled", message: "Its data has not been loaded yet." } }]);
  const { unmount } = open(table("materialized_view"));
  expect(await screen.findByText("This view has no data yet")).toBeDefined();
  unmount();
  answer = () => ndjson([failure("55000")]);
  open(table("materialized_view"));
  expect(await screen.findByText("PostgreSQL says no.")).toBeDefined();
});
