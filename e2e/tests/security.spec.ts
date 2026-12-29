import { development, path } from "../environment.ts";
import { expect, test } from "../fixtures.ts";

test("pages have the security headers", async ({ request }) => {
  test.skip(development, "Vite serves the page");
  const headers = (await request.get("/")).headers();
  expect(headers).toMatchObject({
    "cross-origin-opener-policy": "same-origin",
    "cross-origin-resource-policy": "same-origin",
    "referrer-policy": "same-origin",
    "x-content-type-options": "nosniff",
  });
  const policy = headers["content-security-policy"]?.split("; ");
  expect(policy).toEqual(
    expect.arrayContaining(["default-src 'none'", "script-src 'self'", "connect-src 'self'", "frame-ancestors 'none'"]),
  );
});

test.describe("session cookie", () => {
  test.use({ role: "viewer" });

  // The environment uses plain HTTP. scripts/smoke-test.sh checks the cookie for HTTPS.
  test("is hidden from scripts and other sites", async ({ page }) => {
    await page.goto("/status");
    expect(await page.context().cookies()).toMatchObject([
      { name: "plotgres_session", path: path === "" ? "/" : path, httpOnly: true, sameSite: "Lax" },
    ]);
    expect(await page.evaluate(() => document.cookie)).toBe("");
  });
});

test("requests from another site are refused", async ({ request }) => {
  const response = await request.post("/api/session", { data: {}, headers: { Origin: "https://other.example" } });
  expect(response.status()).toBe(403);
  expect(await response.json()).toMatchObject({ error: { code: "cross_origin" } });
});
