import { expect, test } from "../fixtures.ts";

test("setup cannot be repeated", async ({ request }) => {
  const status = await request.get("/api/setup");
  expect(await status.json()).toEqual({ needed: false, password_reset: true });

  const repeated = await request.post("/api/setup", {
    data: { token: "any", email: "second@example.com", name: "Second", password: "made-up password" },
  });
  expect(repeated.status()).toBe(409);
  expect(await repeated.json()).toMatchObject({ error: { code: "setup_complete" } });
});
