import { randomUUID } from "node:crypto";

import { accounts, type Role } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { listed } from "../library.ts";

const newUser = () => ({
  email: `${randomUUID()}@example.com`,
  name: "New user",
  role: "viewer",
  password: "made-up password",
});

const expected: { role: Role | undefined; account: number; listUsers: number; createUser: number }[] = [
  { role: undefined, account: 401, listUsers: 401, createUser: 401 },
  { role: "viewer", account: 200, listUsers: 403, createUser: 403 },
  { role: "editor", account: 200, listUsers: 403, createUser: 403 },
  { role: "administrator", account: 200, listUsers: 200, createUser: 201 },
];

for (const { role, account, listUsers, createUser } of expected) {
  test.describe(role ?? "signed out", () => {
    test.use({ role });

    test("can use only what the role allows", async ({ request }) => {
      const own = await request.get("/api/account");
      expect(own.status()).toBe(account);
      if (role !== undefined) {
        expect(await own.json()).toMatchObject({ email: accounts[role].email, role });
      }
      expect((await request.get("/api/users")).status()).toBe(listUsers);
      expect((await request.post("/api/users", { data: newUser() })).status()).toBe(createUser);
    });
  });
}

test.describe("what a viewer sees", () => {
  test.use({ role: "viewer" });

  test("answers, but nothing to change them with", async ({ page, library, browserErrors }) => {
    const connection = await library.connection();
    const question = await library.question(
      connection,
      "select id, name from products where id <= {{most}} order by id",
      {
        parameters: [{ name: "most", label: "Highest number", type: "integer", default_value: "2", required: true }],
      },
    );
    await page.goto(listed("questions", question.name));
    const navigation = page.getByRole("navigation", { name: "Main" });
    await expect(navigation.getByRole("link")).toHaveText([
      "Dashboards",
      "Questions",
      "Library",
      "Alerts",
      "Reports",
      "Event markers",
    ]);
    await expect(page.getByRole("button", { name: "Create" })).toBeHidden();
    await page.getByRole("button", { name: `Actions for ${question.name}` }).click();
    await expect(page.getByRole("menuitem")).toHaveText(["Details", "Add to favourites"]);
    await page.keyboard.press("Escape");

    await page.getByRole("link", { name: question.name }).click();
    await expect(page.getByText(/^2 rows in/)).toBeVisible();
    await expect(page.getByRole("textbox", { name: /^SQL/ })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Save", exact: true })).toBeHidden();
    await page.getByLabel(/^Highest number/).fill("5");
    await page.getByRole("button", { name: "Run" }).click();
    await expect(page.getByText(/^5 rows in/)).toBeVisible();
    await screenshot(page, "question-viewer");

    await page.goto("/questions/new");
    await expect(page.getByRole("heading", { name: "No database you can query" })).toBeVisible();
    await page.goto("/connections/new");
    await expect(page.getByRole("heading", { name: "Page not found" })).toBeVisible();
    // Hiding is only a courtesy: the server decides.
    browserErrors.expect(/status of 403/);
    for (const [path, data] of [
      [`/api/connections/${connection.id}/run`, { sql: "select 1" }],
      [`/api/connections/${connection.id}/schema/refresh`, {}],
      ["/api/dashboards", { name: "Mine", cards: [] }],
    ] as const) {
      expect((await page.request.post(path, { data })).status()).toBe(403);
    }
    expect((await page.request.get(`/api/connections/${connection.id}/schema`)).status()).toBe(403);
  });
});
