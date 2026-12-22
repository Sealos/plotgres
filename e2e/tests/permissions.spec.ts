import { randomUUID } from "node:crypto";

import { accounts, type Role } from "../environment.ts";
import { expect, test } from "../fixtures.ts";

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
