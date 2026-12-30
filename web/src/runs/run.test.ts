import { afterEach, expect, it, vi } from "vitest";

import { columnsLine, lastLine, ndjson, sourceLine, stateLine, testClient } from "../test/api";
import { run } from "./run";

const header = columnsLine(["n", "integer"]);
const request = { path: "/api/questions/1/run", body: {} };
const answer = (response: () => Response | Promise<Response>) => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(response())),
  );
};
const start = (signal = new AbortController().signal) => run(testClient(), request, signal);

afterEach(() => {
  vi.unstubAllGlobals();
});

it("collects the rows", async () => {
  answer(() => ndjson([header, ["1"], ["2"], { ...lastLine, truncated: true, has_gaps: true }]));
  const outcome = await start();
  expect(outcome).toMatchObject({
    state: "succeeded",
    duration: 12,
    result: { rowCount: 2, truncated: true, hasGaps: true },
  });
  expect(outcome.state === "succeeded" && outcome.result.value(1, 0)).toBe("2");
});

it("passes on what the query waits for, and shows no rows before there are columns", async () => {
  // Each line arrives by itself.
  const lines = [
    sourceLine(3),
    ...(["waiting_for_own", "waiting_for_others", "running"] as const).map(stateLine),
    header,
    stateLine("running"),
    ["1"],
    lastLine,
  ];
  answer(
    () =>
      new Response(
        new ReadableStream<Uint8Array>({
          async start(controller) {
            for (const line of lines) {
              controller.enqueue(new TextEncoder().encode(`${JSON.stringify(line)}\n`));
              await new Promise((resolve) => setTimeout(resolve));
            }
            controller.close();
          },
        }),
      ),
  );
  const states: unknown[] = [];
  const columns: number[] = [];
  const outcome = await run(testClient(), request, new AbortController().signal, {
    onState: (waiting) => {
      states.push(waiting);
    },
    onProgress: (result) => {
      columns.push(result.columns.length);
    },
  });
  expect(outcome).toMatchObject({ state: "succeeded", result: { rowCount: 1 } });
  expect(states).toEqual(["own", "others", undefined, undefined]);
  expect(columns).not.toHaveLength(0);
  expect(columns).not.toContain(0);
});

it("has the error of PostgreSQL, also after some rows", async () => {
  const error = { code: "sql_error", message: "division by zero", sqlstate: "22012", position: 8 };
  answer(() => ndjson([header, ["1"], { ...lastLine, error }]));
  expect(await start()).toEqual({
    state: "failed",
    duration: 12,
    error: { code: "sql_error", message: "division by zero", sqlState: "22012", position: 8 },
  });
});

it("has the identifier of a request that the server log says more about", async () => {
  answer(() =>
    ndjson([{ ...lastLine, error: { code: "internal_error", message: "Something went wrong.", request_id: "R1" } }]),
  );
  expect(await start()).toMatchObject({ error: { requestId: "R1" } });
});

it("does not take a cut stream for a whole result", async () => {
  answer(() => ndjson([header, ["1"]]));
  expect(await start()).toMatchObject({
    state: "failed",
    error: { message: expect.stringContaining("connection was lost") as string },
  });
});

it("tells an answer without a stream", async () => {
  answer(() =>
    Response.json(
      { error: { code: "parameter_required", message: "Enter a value for since.", request_id: "r1" } },
      { status: 422 },
    ),
  );
  expect(await start()).toEqual({
    state: "failed",
    error: {
      code: "parameter_required",
      refusal: "parameter_required",
      message: "Enter a value for since.",
      requestId: "r1",
    },
  });
});

it("is cancelled by its signal and by the server", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(
      (_: string, { signal }: RequestInit) =>
        new Promise((_resolve, reject) => {
          signal?.addEventListener("abort", () => {
            reject(new DOMException("Aborted", "AbortError"));
          });
        }),
    ),
  );
  const controller = new AbortController();
  const running = start(controller.signal);
  controller.abort();
  expect(await running).toMatchObject({ state: "cancelled" });

  answer(() => ndjson([{ ...lastLine, error: { code: "query_canceled", message: "The query was cancelled." } }]));
  expect(await start()).toEqual({ state: "cancelled", duration: 12 });
});
