import { act, render, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router";

import type { Card } from "../api/types";
import { SessionContext } from "../session/session";
import { columnsLine, lastLine, ndjson, testQuestion, testSession } from "../test/api";
import { placeCards } from "../test/places";
import { DashboardView } from "./DashboardView";
import { distancesFromScreen, takeNearest } from "./onScreen";
import { type CardJob, takeNext, useCardRuns } from "./useCardRuns";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const job = (key: string, connection = "c"): CardJob => ({
  key,
  path: `/${key}`,
  body: {},
  question: testQuestion({ connection: { id: connection, name: connection } }),
});

describe("the next card", () => {
  /** The order in which cards run, if each one ends before the next begins. */
  const orderOf = (distances: Record<string, number>) => {
    const all = ["a", "b", "c", "d", "e", "f"].map((key) => ({ key }));
    const queue = [...all];
    return all.map(() => takeNearest(queue, () => new Map(Object.entries(distances)))?.key).join("");
  };

  it("is one on the screen, and then what is nearest, in the order of the dashboard", () => {
    expect(orderOf({})).toBe("abcdef");
    expect(orderOf({ a: 900, b: 400, c: 0, d: 0, e: 300, f: 400 })).toBe("cdebfa");
    // One that the page does not have is on a tab that is not open.
    expect(orderOf({ a: 100, b: 200, d: 50, e: 0, f: 1 })).toBe("efdabc");
  });

  it("is on the screen before any connection gets its share, and never more than that", () => {
    const distances = new Map([
      ["a1", 0],
      ["a2", 0],
      ["a3", 0],
      ["a4", 0],
      ["b1", 500],
      ["b2", 100],
    ]);
    const queue = [job("b1", "b"), job("b2", "b"), ...["a1", "a2", "a3", "a4"].map((key) => job(key, "a"))];
    const active = new Set<CardJob>();
    const taken: string[] = [];
    for (
      let next = takeNext(queue, active, () => distances);
      next !== undefined;
      next = takeNext(queue, active, () => distances)
    ) {
      active.add(next);
      taken.push(next.key);
    }
    // The fourth has to wait for its connection, and then the others need not.
    expect(taken).toEqual(["a1", "a2", "a3", "b2", "b1"]);
    expect(queue.map(({ key }) => key)).toEqual(["a4"]);
  });

  it("is looked for on the page only if several could be it", () => {
    const look = vi.fn(() => new Map<string, number>());
    const some = (...keys: string[]) => keys.map((key) => job(key));
    // No place at all, none on this connection, nobody waits, only one waits, and only one of two has a place.
    expect(
      takeNext(some("f", "g"), new Set(["a", "b", "c", "d", "e"].map((key) => job(key, key))), look),
    ).toBeUndefined();
    expect(takeNext(some("d", "e"), new Set(some("a", "b", "c")), look)).toBeUndefined();
    expect(takeNext([], new Set<CardJob>(), look)).toBeUndefined();
    expect(takeNext(some("a"), new Set<CardJob>(), look)?.key).toBe("a");
    expect(takeNext([job("d"), job("e", "other")], new Set(some("a", "b", "c")), look)?.key).toBe("e");
    expect(takeNearest<{ key: string }>([], look)).toBeUndefined();
    expect(takeNearest([{ key: "a" }], look)?.key).toBe("a");
    expect(look).not.toHaveBeenCalled();
    expect(takeNext(some("a", "b"), new Set<CardJob>(), look)?.key).toBe("a");
    expect(look).toHaveBeenCalledTimes(1);
  });
});

describe("a dashboard that is longer than the screen", () => {
  const keys = ["a", "b", "c", "d", "e", "f", "g", "h"];
  const cards = keys.map((id, index): Card => ({
    id,
    kind: "question",
    status: "ready",
    title: id,
    question: testQuestion(),
    x: 0,
    y: index,
    width: 12,
    height: 1,
  }));
  let answers = new Map<string, () => void>();
  let asked: string[] = [];
  beforeEach(() => {
    answers = new Map();
    asked = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (path: string) =>
          new Promise<Response>((resolve) => {
            asked.push(path.slice(1));
            answers.set(path.slice(1), () => {
              resolve(ndjson([columnsLine(["n", "integer"]), ["1"], lastLine]));
            });
          }),
      ),
    );
  });

  const started: { current?: ReturnType<typeof useCardRuns> } = {};
  function Page() {
    const all = useCardRuns();
    started.current = all;
    return <DashboardView folderId="f" filters={[]} values={{}} cards={cards} runs={all.runs} />;
  }
  const answer = async (key: string) => {
    const count = asked.length;
    await act(async () => {
      answers.get(key)?.();
      await Promise.resolve();
    });
    await waitFor(() => {
      expect(started.current?.runs.get(key)?.refreshing).toBe(false);
    });
    return asked.slice(count);
  };

  it("runs what somebody scrolls to before the rest, and all in the end", async () => {
    const scrollTo = placeCards(keys);
    render(
      <MemoryRouter>
        <SessionContext value={testSession()}>
          <Page />
        </SessionContext>
      </MemoryRouter>,
    );
    expect(distancesFromScreen().get("c")).toBe(768);
    act(() => {
      started.current?.start(keys.map((key) => job(key)));
    });
    expect(asked).toEqual(["a", "b", "c"]);
    scrollTo("g");
    expect(await answer("a")).toEqual(["g"]);
    // Nothing that runs already is stopped for it. Beside the screen, both sides are as near.
    expect(await answer("b")).toEqual(["f"]);
    scrollTo("d");
    expect(await answer("c")).toEqual(["d"]);
    expect(await answer("d")).toEqual(["e"]);
    expect(await answer("e")).toEqual(["h"]);
    for (const key of ["f", "g", "h"]) {
      expect(started.current?.running).toBe(true);
      expect(await answer(key)).toEqual([]);
    }
    expect(started.current?.running).toBe(false);
  });

  it("runs what waits for a tab that was left after the open one", async () => {
    placeCards(keys);
    render(
      <MemoryRouter>
        <SessionContext value={testSession()}>
          <Page />
        </SessionContext>
      </MemoryRouter>,
    );
    act(() => {
      started.current?.start(["old1", "old2", "old3", "old4", "old5"].map((key) => job(key)));
    });
    act(() => {
      started.current?.start([job("h"), job("a")]);
    });
    expect(asked).toEqual(["old1", "old2", "old3"]);
    expect(await answer("old1")).toEqual(["a"]);
    expect(await answer("old2")).toEqual(["h"]);
    expect(await answer("old3")).toEqual(["old4"]);
  });

  it("begins with the cards on the screen when all of them run again", () => {
    const scrollTo = placeCards(keys);
    render(
      <MemoryRouter>
        <SessionContext value={testSession()}>
          <Page />
        </SessionContext>
      </MemoryRouter>,
    );
    scrollTo("e");
    act(() => {
      started.current?.start(keys.map((key) => job(key)));
    });
    expect(asked).toEqual(["e", "d", "f"]);
  });
});
