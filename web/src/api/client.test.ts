import { describe, expect, it, vi } from "vitest";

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

  it("says that it is JSON even without a body, which the server requires", async () => {
    const { api, fetch } = setUp(() => Promise.resolve(new Response(null, { status: 204 })));
    expect(await api.request("/api/session", { method: "DELETE" })).toBeUndefined();
    expect(fetch.mock.calls[0]?.[1].headers).toMatchObject({ "Content-Type": "application/json" });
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

  it("is not a wrong password", async () => {
    const { api, onSignedOut } = setUp(failure(401, "invalid_credentials"));
    await expect(api.request("/api/session", { method: "POST" })).rejects.toMatchObject({ status: 401 });
    expect(onSignedOut).not.toHaveBeenCalled();
  });
});
