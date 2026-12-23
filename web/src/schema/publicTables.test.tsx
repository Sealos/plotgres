import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { SessionContext } from "../session/session";
import { testSession } from "../test/api";
import { serve } from "../test/server";
import { usePublicTables } from "./publicTables";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const route = "GET /api/connections/c1/public-tables";
const session = testSession();
const wrapper = ({ children }: { children: ReactNode }) => <SessionContext value={session}>{children}</SessionContext>;

it("asks once the schema is there, and again when it was read anew or somebody comes back later", async () => {
  let tables = [{ schema: "public", name: "orders", places: [0] }];
  const places = [{ dashboard: null, question: null, links: 1, paused: false, doubt: "" }];
  const { sent } = serve({ [route]: () => Response.json({ tables, places }) });
  const { result, rerender } = renderHook(({ loadedAt }: { loadedAt: string | undefined }) => usePublicTables("c1", loadedAt), { wrapper, initialProps: { loadedAt: undefined as string | undefined } });
  expect(result.current.state).toBe("loading");
  expect(sent(route)).toHaveLength(0);
  rerender({ loadedAt: "1" });
  await waitFor(() => { expect(result.current.statusOf("public", "orders")).toBe("yes"); });
  expect(result.current.statusOf("public", "customers")).toBe("no");
  expect(sent(route)).toHaveLength(1);

  tables = [];
  rerender({ loadedAt: "2" });
  // The answer from before does not count any more.
  expect(result.current.statusOf("public", "customers")).toBe("maybe");
  await waitFor(() => { expect(result.current.statusOf("public", "orders")).toBe("no"); });
  expect(sent(route)).toHaveLength(2);

  act(() => { window.dispatchEvent(new Event("focus")); });
  expect(sent(route)).toHaveLength(2);
  const now = Date.now();
  vi.spyOn(Date, "now").mockReturnValue(now + 60_000);
  act(() => { window.dispatchEvent(new Event("focus")); });
  await waitFor(() => { expect(sent(route)).toHaveLength(3); });
});
