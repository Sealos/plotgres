import { describe, expect, it, vi } from "vitest";

import { askAhead, forgetAhead } from "./ahead";
import { createApiClient } from "./client";
import { isAborted } from "./errors";

function setUp(answer: (path: string, init: RequestInit) => Promise<Response>) {
  const fetch = vi.fn(answer);
  vi.stubGlobal("fetch", fetch);
  const onSignedOut = vi.fn();
  return { fetch, onSignedOut, api: createApiClient({ onSignedOut }) };
}

const failure = (status: number, code: string) => () =>
  Promise.resolve(Response.json({ error: { code, message: "A message.", request_id: "r1" } }, { status }));

describe("requests", () => {
  it("sends JSON and returns the body", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(Response.json({ id: "1" })));
    expect(await api.request("/api/things", { method: "POST", body: { a: 1 } })).toEqual({ id: "1" });
    expect(fetch.mock.calls[0]?.[1]).toMatchObject({
      method: "POST",
      body: '{"a":1}',
      headers: { "Content-Type": "application/json" },
    });
  });

  it("keeps what it knows if nothing changed since", async () => {
    const state = 'W/"one"';
    const { api, fetch } = setUp((_, { headers }) =>
      Promise.resolve(
        new Headers(headers).get("If-None-Match") === state
          ? new Response(null, { status: 304 })
          : Response.json({ id: "1" }, { headers: { ETag: state } }),
      ),
    );
    const known = await api.request("/api/things");
    expect(await api.request("/api/things", { known })).toBe(known);
    // What did not come from the server has no state that it could compare.
    expect(await api.request("/api/things", { known: { id: "2" } })).toEqual({ id: "1" });
    expect(fetch.mock.calls.map(([, { headers }]) => new Headers(headers).get("If-None-Match"))).toEqual([
      null,
      state,
      null,
    ]);
  });

  it("asks for the lines about the state of a query, but only with a stream", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(Response.json({ row_count: 0 })));
    await api.stream("/api/rows").next();
    await api.request("/api/things");
    expect(fetch.mock.calls.map(([, { headers }]) => new Headers(headers).get("Plotgres-Result-States"))).toEqual([
      "1",
      null,
    ]);
  });

  it("says that it is JSON even without a body, which the server requires", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(new Response(null, { status: 204 })));
    expect(await api.request("/api/session", { method: "DELETE" })).toBeUndefined();
    expect(fetch.mock.calls[0]?.[1].headers).toMatchObject({ "Content-Type": "application/json" });
  });

  it("names the user, and reports that the session belongs to someone else", async () => {
    const { fetch, onSignedOut } = setUp(failure(409, "other_user"));
    const onOtherUser = vi.fn();
    const api = createApiClient({ userId: "u1", onSignedOut, onOtherUser });
    await expect(api.request("/api/things", { method: "POST" })).rejects.toMatchObject({ code: "other_user" });
    await expect(api.download("/api/file")).rejects.toMatchObject({ code: "other_user" });
    expect(fetch.mock.calls.map(([, { headers }]) => new Headers(headers).get("Plotgres-User-Id"))).toEqual([
      "u1",
      "u1",
    ]);
    expect(onOtherUser).toHaveBeenCalledTimes(2);
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("turns the error shape into an ApiError", async () => {
    const { api } = setUp(failure(409, "email_taken"));
    await expect(api.request("/api/users")).rejects.toMatchObject({
      code: "email_taken",
      message: "A message.",
      status: 409,
      requestId: "r1",
    });
  });

  it("explains an answer that is not from Plotgres", async () => {
    const { api } = setUp(() => Promise.resolve(new Response("<h1>Bad gateway</h1>", { status: 502 })));
    await expect(api.request("/api/users")).rejects.toMatchObject({ code: "unexpected_response", status: 502 });
  });

  it("explains that the server cannot be reached", async () => {
    const { api } = setUp(() => Promise.reject(new TypeError("Failed to fetch")));
    await expect(api.request("/api/users")).rejects.toMatchObject({ code: "unreachable" });
  });

  it("passes on a cancellation unchanged", async () => {
    const { api } = setUp((_, init) => Promise.reject(init.signal?.reason as Error));
    const error: unknown = await api
      .request("/api/users", { signal: AbortSignal.abort() })
      .catch((reason: unknown) => reason);
    expect(isAborted(error)).toBe(true);
  });
});

describe("an ended session", () => {
  it("is reported once per request, also for streams", async () => {
    const { api, onSignedOut } = setUp(failure(401, "sign_in_required"));
    await expect(api.request("/api/users")).rejects.toMatchObject({ status: 401 });
    await expect(api.stream("/api/rows").next()).rejects.toMatchObject({ status: 401 });
    expect(onSignedOut).toHaveBeenCalledTimes(2);
  });

  it("is reported if it ends after a stream began", async () => {
    const last = (code: string) => () =>
      Promise.resolve(new Response(`{"state":"waiting_for_own"}\n{"row_count":0,"error":{"code":"${code}"}}\n`));
    for (const [code, times] of [
      ["sign_in_required", 1],
      ["too_many_queries", 0],
    ] as const) {
      const { api, onSignedOut } = setUp(last(code));
      const lines: unknown[] = [];
      for await (const batch of api.stream("/api/rows")) {
        lines.push(...batch);
      }
      expect(lines).toHaveLength(2);
      expect(onSignedOut).toHaveBeenCalledTimes(times);
    }
  });

  it("is not a wrong password", async () => {
    const { api, onSignedOut } = setUp(failure(401, "invalid_credentials"));
    await expect(api.request("/api/session", { method: "POST" })).rejects.toMatchObject({ status: 401 });
    expect(onSignedOut).not.toHaveBeenCalled();
  });
});

describe("a cancellation with a reason of the caller", () => {
  const reason = new Error("The user left.");

  /** Answers with a body that fails with the reason once the request is cancelled. */
  function answerThenHang(status: number) {
    return (_: string, init: RequestInit) =>
      Promise.resolve(
        new Response(
          new ReadableStream({
            start(controller) {
              init.signal?.addEventListener("abort", () => {
                controller.error(init.signal?.reason);
              });
            },
          }),
          { status },
        ),
      );
  }

  it.each([200, 500])("is passed on after the headers of a %i arrived", async (status) => {
    const { api } = setUp(answerThenHang(status));
    const controller = new AbortController();
    const request = api.request("/api/users", { signal: controller.signal });
    setTimeout(() => {
      controller.abort(reason);
    });
    await expect(request).rejects.toBe(reason);
    expect(isAborted(reason, controller.signal)).toBe(true);
  });

  it("is passed on by a stream", async () => {
    const { api } = setUp(answerThenHang(200));
    const controller = new AbortController();
    const next = api.stream("/api/rows", { signal: controller.signal }).next();
    setTimeout(() => {
      controller.abort(reason);
    });
    await expect(next).rejects.toBe(reason);
  });
});

describe("a request that was sent ahead", () => {
  /** Answers when it is told to, and gives up with its signal, as fetch does. */
  function slowly() {
    let answer: (response: Response) => void = () => undefined;
    const set = setUp(
      (_, { signal }) =>
        new Promise((resolve, reject) => {
          answer = resolve;
          signal?.addEventListener("abort", () => {
            // oxlint-disable-next-line typescript/prefer-promise-reject-errors
            reject(signal.reason);
          });
        }),
    );
    return {
      ...set,
      answer: (response: Response) => {
        answer(response);
      },
    };
  }

  it("answers the first client that asks, and no other", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(Response.json({ id: "1" })));
    askAhead("/api/account");
    await api.request("/api/account");
    expect(fetch).toHaveBeenCalledTimes(1);
    await api.request("/api/account");
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it("ends when whoever took it gives up, and its answer has no effect any more", async () => {
    const { api, fetch, onSignedOut, answer } = slowly();
    askAhead("/api/account");
    const controller = new AbortController();
    const request = api.request("/api/account", { signal: controller.signal });
    const reason = new Error("Another page opened.");
    controller.abort(reason);
    await expect(request).rejects.toBe(reason);
    expect(fetch.mock.calls[0]?.[1].signal?.aborted).toBe(true);
    answer(await failure(401, "sign_in_required")());
    await new Promise((resolve) => setTimeout(resolve));
    expect(onSignedOut).not.toHaveBeenCalled();
  });

  it("is left for others by a client that gave up before it asked", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(Response.json({ id: "1" })));
    askAhead("/api/account");
    await api.request("/api/account", { signal: AbortSignal.abort() }).catch(() => undefined);
    expect(fetch.mock.calls[0]?.[1].signal?.aborted).toBe(false);
    fetch.mockClear();
    await api.request("/api/account");
    expect(fetch).not.toHaveBeenCalled();
  });

  it("ends when it is forgotten", () => {
    const { fetch } = slowly();
    askAhead("/api/account");
    forgetAhead();
    expect(fetch.mock.calls[0]?.[1].signal?.aborted).toBe(true);
  });
});
