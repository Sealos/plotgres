import type { Page } from "@playwright/test";

import { accounts } from "../environment.ts";
import { expect, test } from "../fixtures.ts";

// Sent by the page itself, so that the browser applies its rules for cookies and origins.
function send(page: Page, method: string, path: string, data?: unknown) {
  return page.evaluate(
    async ([method, path, body]) => {
      const response = await fetch(path, {
        method,
        headers: { "Content-Type": "application/json" },
        ...(body === undefined ? {} : { body }),
      });
      return response.status;
    },
    [method, path, data === undefined ? undefined : JSON.stringify(data)] as const,
  );
}

test("a person signs in and out", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  const { email, name, password } = accounts.viewer;
  await page.goto("/");
  expect(await send(page, "GET", "/api/account")).toBe(401);

  expect(await send(page, "POST", "/api/session", { email, password })).toBe(200);
  expect(await send(page, "GET", "/api/account")).toBe(200);
  await page.reload();
  expect(await (await page.request.get("/api/account")).json()).toMatchObject({ email, name, role: "viewer" });

  const cookies = await page.context().cookies();
  expect(await send(page, "DELETE", "/api/session")).toBe(204);
  expect(await page.context().cookies()).toEqual([]);
  // The session itself has ended, not only the cookie.
  await page.context().addCookies(cookies);
  expect(await send(page, "GET", "/api/account")).toBe(401);
});

test("a wrong password and an unknown account get the same answer", async ({ request }) => {
  const answers = [];
  for (const email of [accounts.editor.email, "nobody@example.com"]) {
    const response = await request.post("/api/session", { data: { email, password: "wrong" } });
    const { error } = (await response.json()) as { error: { code: string; message: string } };
    answers.push({ status: response.status(), code: error.code, message: error.message });
  }
  expect(answers[0]).toMatchObject({ status: 401, code: "invalid_credentials" });
  expect(answers[1]).toEqual(answers[0]);
});
