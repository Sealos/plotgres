import { renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { Catalog } from "../sql/catalog";
import { useColumnValues } from "./useColumnValues";

const request = vi.fn();
const api = { request };
vi.mock("../session/session", () => ({ useSession: () => ({ api }) }));

const country = { schema: "public", table: "orders", column: "country" };

it("asks once for each column, until the schema is read again", async () => {
  request.mockResolvedValue({ values: ["ch"] });
  const catalog: Catalog = { loaded_at: "1", schemas: [] };
  const { result, rerender } = renderHook(({ known }) => useColumnValues("c1", known), { initialProps: { known: catalog } });
  expect(await result.current?.(country)).toEqual(["ch"]);
  await result.current?.(country);
  expect(request).toHaveBeenCalledExactlyOnceWith("/api/connections/c1/column-values", { method: "POST", body: country });
  await result.current?.({ ...country, column: "city" });
  expect(request).toHaveBeenCalledTimes(2);
  rerender({ known: { ...catalog, loaded_at: "2" } });
  await result.current?.(country);
  expect(request).toHaveBeenCalledTimes(3);
});

it("asks again after a while, and soon if there was nothing", async () => {
  request.mockReset().mockRejectedValueOnce(new Error("no")).mockResolvedValue({ values: ["ch"] });
  const catalog: Catalog = { loaded_at: "", schemas: [] };
  const { result } = renderHook(() => useColumnValues("c1", catalog));
  const start = Date.now();
  const at = async (seconds: number) => {
    vi.spyOn(Date, "now").mockReturnValue(start + seconds * 1000);
    return result.current?.(country);
  };
  expect([await at(0), await at(20), await at(40), await at(300), await at(400)]).toEqual([[], [], ["ch"], ["ch"], ["ch"]]);
  expect(request).toHaveBeenCalledTimes(3);
});

it("has no values if the request fails, and asks nothing without a schema", async () => {
  request.mockRejectedValue(new Error("no"));
  const { result } = renderHook(() => useColumnValues("c1", { loaded_at: "", schemas: [] }));
  expect(await result.current?.(country)).toEqual([]);
  expect(renderHook(() => useColumnValues("c1", undefined)).result.current).toBeUndefined();
});
