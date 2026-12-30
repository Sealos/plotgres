import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { createLooks } from "./people";

beforeEach(() => {
  vi.useFakeTimers();
});
afterEach(() => {
  vi.useRealTimers();
});

const operator = { email: "operator@example.com", password: "a" };
const visitor = { email: "visitor@example.com", password: "b" };
const users = { users: [{ id: "u7", email: "lena@example.com" }] };

function start(lookStatus = 201) {
  const calls: string[] = [];
  const looks = createLooks(
    (method, path, body) => {
      calls.push(
        `${method} ${path}${body === undefined ? "" : ` ${"email" in body ? String(body.email) : JSON.stringify(body)}`}`,
      );
      return Promise.resolve({
        status: path === "/api/look" ? lookStatus : 200,
        body: path === "/api/users" ? users : {},
      });
    },
    operator,
    visitor,
  );
  return { calls, looks };
}
const asked = (email: string) => new TextEncoder().encode(JSON.stringify({ user_id: email }));
const began = ["POST /api/session operator@example.com", "GET /api/users", 'POST /api/look {"user_id":"u7"}'];
const ended = ["DELETE /api/session", "POST /api/session visitor@example.com"];

test("the operator looks for the visitor, who is signed in again afterwards", async () => {
  const { calls, looks } = start();
  expect((await looks.answer("POST", "/api/look", asked("lena@example.com")))?.status).toBe(201);
  expect(calls).toEqual(began);
  expect((await looks.answer("DELETE", "/api/look", null))?.status).toBe(204);
  expect(calls).toEqual([...began, ...ended]);
});

test("nobody ever becomes the operator, also not when the time is over or it fails", async () => {
  const { calls, looks } = start();
  await looks.answer("POST", "/api/look", asked("lena@example.com"));
  await vi.advanceTimersByTimeAsync(15 * 60_000);
  expect(calls).toEqual([...began, ...ended]);
  const failing = start(404);
  await failing.looks.answer("POST", "/api/look", asked("lena@example.com"));
  expect(failing.calls).toEqual([...began, ...ended]);
});

test("everything else goes to the server", () => {
  expect(start().looks.answer("GET", "/api/dashboards", null)).toBeUndefined();
});
