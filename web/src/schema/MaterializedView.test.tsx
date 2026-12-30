import { render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { MaterializedViewDetails, sizeText } from "./MaterializedView";

afterEach(() => {
  vi.unstubAllGlobals();
});

function open(view: object) {
  serve({ "GET /api/connections/c1/materialized-view?schema=public&name=sales": () => Response.json(view) });
  render(
    <SessionContext value={testSession()}>
      <MaterializedViewDetails connectionId="c1" schema="public" name="sales" />
    </SessionContext>,
  );
}

it("shows the size, the age of the statistics and the definition", async () => {
  open({
    size_bytes: 1_572_864,
    populated: true,
    analyzed_at: new Date(Date.now() - 7_200_000).toISOString(),
    definition: "SELECT 1",
  });
  expect(await screen.findByText("1.5 MB with its indexes")).toBeDefined();
  expect(screen.getByText("2 hours ago").tagName).toBe("TIME");
  expect(screen.getByText("SELECT").closest("pre")?.textContent).toBe("SELECT 1");
});

it("warns if it is not filled, and has no definition for those who may not read SQL", async () => {
  open({ size_bytes: 0, populated: false });
  expect((await screen.findByText(/has no data yet/)).textContent).toBe(
    "This view has no data yet, so it cannot be asked.",
  );
  expect(screen.queryByText("Definition")).toBeNull();
  expect(screen.queryByText(/statistics/i)).toBeNull();
});

it("says how to fill it to those who may write SQL", async () => {
  open({ size_bytes: 0, populated: false, definition: "SELECT 1" });
  expect((await screen.findByText(/has no data yet/)).textContent).toContain("REFRESH MATERIALIZED VIEW");
});

it("writes sizes as PostgreSQL does", () => {
  expect([0, 1023, 8192, 1_048_575, 5 * 2 ** 40, 2 ** 60].map(sizeText)).toEqual([
    "0 bytes",
    "1,023 bytes",
    "8 kB",
    "1,024 kB",
    "5 TB",
    "1,048,576 TB",
  ]);
});
