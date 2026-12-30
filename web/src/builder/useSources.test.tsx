import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { expect, it, vi } from "vitest";

import { type Library, LibraryContext } from "../app/library";
import { SessionContext } from "../session/session";
import type { Catalog } from "../sql/catalog";
import { testSession } from "../test/api";
import { useNameOf, useSources } from "./useSources";

const idOf = (n: number) => `aaaaaaaa-0000-4000-8000-${String(n).padStart(12, "0")}`;
const question = (n: number, name: string) => ({
  id: idOf(n),
  name,
  description: "",
  tags: [],
  kind: "builder",
  connection: { id: "c1", name: "Shop" },
  visualization_type: "table",
});
const catalog = {
  schemas: [{ name: "public", tables: ["orders", "people"].map((name) => ({ name, kind: "table", columns: [] })) }],
} as unknown as Catalog;

function show(more: boolean) {
  const session = testSession();
  const far = question(900, "Orders of last year");
  const request = vi.spyOn(session.api, "request").mockImplementation((path) => {
    if (path.startsWith("/api/library/search")) {
      return Promise.resolve({ items: [] } as never);
    }
    const query = new URLSearchParams(path.split("?")[1]);
    if (!query.has("item") && query.get("question_kind") !== "builder") {
      // As the server: the ones in SQL fill the page.
      return Promise.resolve({
        items: Array.from({ length: 100 }, (_, n) => ({ ...question(n, `In SQL ${String(n)}`), kind: "sql" })),
        next_after: "x",
      } as never);
    }
    return Promise.resolve({
      items: query.get("q") === "orders" || query.has("item") ? [far] : [question(1, "Sums")],
      next_after: null,
    } as never);
  });
  const resource = <Data,>(data: Data) => ({
    data,
    error: undefined,
    loading: false,
    reload: () => undefined,
    replace: () => undefined,
  });
  const library = {
    questions: resource({ questions: [question(1, "Sums")], more, total: more ? 1000 : 1 }),
    dashboards: resource({ dashboards: [], more: false, total: 0 }),
    folders: resource({ folders: [] }),
    changes: 0,
  } as unknown as Library;
  const wrapper = ({ children }: { children: ReactNode }) => (
    <SessionContext value={session}>
      <LibraryContext value={library}>{children}</LibraryContext>
    </SessionContext>
  );
  const shown = renderHook(
    () => ({ sources: useSources(catalog, undefined, "c1", undefined), name: useNameOf(idOf(900)) }),
    { wrapper },
  );
  return { ...shown, asked: () => request.mock.calls.map(([path]) => path) };
}

it("asks the server for the questions of a large library, and searches the tables here", async () => {
  const { result, asked } = show(true);
  const names = () => result.current.sources.groups.flatMap(({ options }) => options.map(({ label }) => label));
  await waitFor(() => {
    expect(names()).toEqual(["orders", "people", "Sums"]);
  });
  act(() => {
    result.current.sources.onSearch?.("orders");
  });
  await waitFor(() => {
    expect(names()).toEqual(["orders", "Orders of last year"]);
  });
  expect(asked()).toContain("/api/library/items?kind=question&question_kind=builder&connection=c1&order=fit&q=orders");
  await waitFor(() => {
    expect(result.current.name).toBe("Orders of last year");
  });
});

it("has everything of a small one, and asks for nothing more", async () => {
  const { result, asked } = show(false);
  await waitFor(() => {
    expect(result.current.sources.groups).toHaveLength(2);
  });
  expect(result.current.sources.onSearch).toBeUndefined();
  expect(asked().some((path) => path.startsWith("/api/library/"))).toBe(false);
});
