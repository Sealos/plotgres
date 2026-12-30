import { renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Catalog } from "../sql/catalog";
import { useColumnValues } from "./useColumnValues";

const request = vi.fn();
const api = { request };
vi.mock("../session/session", () => ({ useSession: () => ({ api }) }));

const country = { schema: "public", table: "orders", column: "country" };
const schema: Catalog = { loaded_at: "1", schemas: [] };

it("asks once at a time, and again whenever values are shown", async () => {
  request.mockResolvedValue({ values: ["ch"] });
  const { result } = renderHook(() => useColumnValues("c1", schema));
  expect(await Promise.all([result.current?.(country), result.current?.(country)])).toEqual([["ch"], ["ch"]]);
  expect(request).toHaveBeenCalledExactlyOnceWith("/api/connections/c1/column-values", {
    method: "POST",
    body: country,
  });
  // Meanwhile an administrator turned the suggestions off.
  request.mockResolvedValue({ values: [] });
  expect(await result.current?.(country)).toEqual([]);
  expect(request).toHaveBeenCalledTimes(2);
});

it("does not ask again for a while if there was nothing, unless the schema is read again", async () => {
  request.mockReset().mockRejectedValueOnce(new Error("no")).mockResolvedValue({ values: [] });
  const { result, rerender } = renderHook(({ known }) => useColumnValues("c1", known), {
    initialProps: { known: schema },
  });
  const start = Date.now();
  const at = async (seconds: number) => {
    vi.spyOn(Date, "now").mockReturnValue(start + seconds * 1000);
    await result.current?.(country);
    return request.mock.calls.length;
  };
  expect([await at(0), await at(20), await at(40), await at(60)]).toEqual([1, 1, 2, 2]);
  await result.current?.({ ...country, column: "city" });
  expect(request).toHaveBeenCalledTimes(3);
  rerender({ known: { ...schema, loaded_at: "2" } });
  expect(await at(61)).toBe(4);
});

it("has no values if the request fails, and asks nothing without a schema", async () => {
  request.mockRejectedValue(new Error("no"));
  const { result } = renderHook(() => useColumnValues("c1", schema));
  expect(await result.current?.(country)).toEqual([]);
  expect(renderHook(() => useColumnValues("c1", undefined)).result.current).toBeUndefined();
});
