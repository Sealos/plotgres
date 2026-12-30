import type { Page } from "@playwright/test";

import { expect, screenshot, signIn, test } from "../fixtures.ts";
import { elsewhere } from "../people.ts";

// Greta is in the groups "Data Team" and "Everyone" at the provider, see openid/dex.yaml. The
// server gives the role viewer to "Everyone", see compose.e2e.yaml.
async function signInWithOpenID(page: Page) {
  await page.goto("/sign-in/oidc");
  await page.getByRole("button", { name: "Sign in with Example Inc." }).click();
  await page.getByPlaceholder("email address").fill("greta@example.org");
  await page.getByPlaceholder("password").fill("made-up password");
  await page.getByRole("button", { name: "Login" }).click();
  await expect(page.getByRole("navigation").first()).toBeVisible();
}

async function signInWithSAML(page: Page, name: string) {
  await page.goto("/sign-in/saml");
  await page.getByRole("button", { name: "Sign in with Example SAML" }).click();
  await page.getByRole("textbox", { name: "Email" }).fill(name);
  await page.getByRole("combobox", { name: "Domain" }).selectOption("example.org");
  await page.getByRole("button", { name: "Sign In" }).click();
  await expect(page.getByRole("navigation").first()).toBeVisible();
}

/** An earlier run can have left the group. */
async function forget(page: Page, group: string) {
  const { groups } = (await (await page.request.get("/api/groups")).json()) as {
    groups: { id: string; group: string }[];
  };
  for (const { id } of groups.filter((one) => one.group === group)) {
    expect(
      (await page.request.delete(`/api/groups/${id}`, { headers: { "Content-Type": "application/json" } })).status(),
    ).toBe(204);
  }
}

const roleOf = async (page: Page) => ((await (await page.request.get("/api/account")).json()) as { role: string }).role;
const connectionsOf = async (page: Page) =>
  ((await (await page.request.get("/api/connections")).json()) as { connections: { id: string; access: string }[] })
    .connections;

async function addGroup(
  page: Page,
  provider: string,
  group: string,
  role: string,
  connection: { name: string },
  access: string,
) {
  await page.goto("/users/groups");
  await page.getByRole("button", { name: "Add a group" }).click();
  await page.getByRole("menuitem", { name: "Use a group of a sign-in provider" }).click();
  const dialog = page.getByRole("dialog", { name: "Add a group of a sign-in provider" });
  await dialog.getByLabel("Provider").selectOption(provider);
  await dialog.getByLabel("Group", { exact: true }).fill(group);
  await dialog.getByLabel("Role").selectOption(role);
  await dialog.getByLabel(connection.name, { exact: true }).selectOption(access);
  await screenshot(page, "groups-add");
  await dialog.getByRole("button", { name: "Add group" }).click();
  await expect(dialog).toBeHidden();
}

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("a group of OpenID Connect gives a role and access, and takes them again", async ({
    page,
    library,
    browser,
  }) => {
    test.slow(); // Two people and a dozen pages.
    const connection = await library.connection({ default_access: "none" });
    await forget(page, "Data Team");
    await addGroup(
      page,
      "Example Inc.",
      "Data Team",
      "Editor: create and change dashboards and questions",
      connection,
      "SQL",
    );
    const groups = page.getByRole("table", { name: "Groups", exact: true });
    await expect(groups.getByRole("row", { name: /Data Team/ })).toContainText(`SQL on ${connection.name}`);
    await page.reload(); // Without the message.
    await expect(groups).toBeVisible();
    await screenshot(page, "groups-list");
    await groups.getByRole("link", { name: "Everyone" }).click();
    await expect(page.getByText("which an environment variable of the server sets")).toBeVisible();
    await page.goto("/settings#groups");
    await page.getByRole("heading", { name: "Groups at providers", exact: true }).scrollIntoViewIfNeeded();
    await screenshot(page, "groups-settings");

    await using greta = await elsewhere(browser);
    await signInWithOpenID(greta.page);
    expect(await roleOf(greta.page)).toBe("editor");
    expect(await connectionsOf(greta.page)).toContainEqual(
      expect.objectContaining({ id: connection.id, access: "sql" }),
    );

    // Both pages say why.
    await page.goto("/users");
    await page.getByRole("link", { name: "Greta Grouped" }).click();
    await expect(
      page.getByText("It comes from the group “Data Team” at Example Inc., so it cannot be changed here."),
    ).toBeVisible();
    await expect(page.getByLabel("Role")).toBeDisabled();
    await expect(page.getByRole("table", { name: "Connected providers" })).toContainText("2 groups");
    await screenshot(page, "groups-user");
    await page.getByRole("tab", { name: "Access" }).click();
    await expect(page.getByRole("row", { name: new RegExp(connection.name) })).toContainText(
      "Group “Data Team” at Example Inc.",
    );
    await screenshot(page, "groups-user-access");
    // On a phone the reason is below the access.
    const size = page.viewportSize() ?? { width: 1280, height: 720 };
    await page.setViewportSize({ width: 375, height: 740 });
    await expect(page.getByRole("cell", { name: /^SQL ?Group “Data Team” at Example Inc\./ })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
    await page.setViewportSize(size);
    await page.goto(`/connections/${connection.id}/access`);
    await expect(page.getByRole("table", { name: "People in these groups" })).toContainText("Greta Grouped");
    await screenshot(page, "groups-connection-access");

    // Without the group, the other one is left.
    await page.goto("/users/groups");
    await groups.getByRole("link", { name: "Data Team" }).click();
    await expect(page.getByRole("table", { name: "People in this group" })).toContainText("Greta Grouped");
    await expect(
      page.getByText("Example Inc. decides who is in this group, so it cannot be changed here."),
    ).toBeVisible();
    await screenshot(page, "groups-provider");
    await page.getByRole("button", { name: "Remove", exact: true }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Remove" }).click();
    // The page of the group has no such row either, so wait for the list first.
    await expect(groups).toBeVisible();
    await expect(groups.getByRole("row", { name: /Data Team/ })).toBeHidden();
    expect(await roleOf(greta.page)).toBe("viewer");
    expect(await connectionsOf(greta.page)).not.toContainEqual(expect.objectContaining({ id: connection.id }));

    await page.goto("/activity/audit");
    await expect(page.getByText("Removed the group Data Team of a sign-in provider").first()).toBeVisible();
    await screenshot(page, "groups-audit");
  });

  test("a group of SAML gives access at the next sign-in", async ({ page, library, browser }) => {
    const connection = await library.connection({ default_access: "none" });
    await using person = await elsewhere(browser);
    await signInWithSAML(person.page, "gustav");
    expect(await connectionsOf(person.page)).not.toContainEqual(expect.objectContaining({ id: connection.id }));
    await forget(page, "gustav");
    await addGroup(page, "Example SAML", "gustav", "None: only access to connections", connection, "View");
    expect(await connectionsOf(person.page)).not.toContainEqual(expect.objectContaining({ id: connection.id }));
    await person.page.context().clearCookies();
    await signInWithSAML(person.page, "gustav");
    expect(await connectionsOf(person.page)).toContainEqual(
      expect.objectContaining({ id: connection.id, access: "view" }),
    );
    await forget(page, "gustav");
  });

  test("the account says what a sign-in with a password ended", async ({ page, library, browser }) => {
    const connection = await library.connection({ default_access: "none" });
    const password = "made-up password";
    await using person = await elsewhere(browser);
    await signInWithSAML(person.page, "gesa");
    const { id, name, email } = (await (await person.page.request.get("/api/account")).json()) as {
      id: string;
      name: string;
      email: string;
    };
    expect(
      (
        await page.request.put(`/api/users/${id}/password`, { data: { password, disconnect_providers: false } })
      ).status(),
    ).toBe(204);
    await forget(page, "gesa");
    await addGroup(page, "Example SAML", "gesa", "None: only access to connections", connection, "View");
    await person.page.context().clearCookies();
    await signInWithSAML(person.page, "gesa");
    expect(await connectionsOf(person.page)).toContainEqual(
      expect.objectContaining({ id: connection.id, access: "view" }),
    );

    await person.page.context().clearCookies();
    await signIn(person.page.request, { name, email, password });
    expect(await connectionsOf(person.page)).not.toContainEqual(expect.objectContaining({ id: connection.id }));
    await person.page.goto("/account");
    const reason = person.page.getByText("You no longer have the access that your groups at Example SAML gave you,");
    await expect(reason).toBeVisible();
    await screenshot(person.page, "groups-account-ended");

    await person.page.context().clearCookies();
    await signInWithSAML(person.page, "gesa");
    await person.page.goto("/account");
    await expect(person.page.getByRole("table", { name: "Connected accounts" })).toBeVisible();
    await expect(reason).toBeHidden();
    await forget(page, "gesa");
  });
});

test.describe("on a phone, as an administrator", () => {
  test.use({ role: "administrator", viewport: { width: 375, height: 740 } });

  test("the groups fit", async ({ page }) => {
    await page.goto("/users/groups");
    await expect(page.getByRole("table", { name: "Groups", exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await screenshot(page, "groups-phone");
    await page.getByRole("button", { name: "Add a group" }).click();
    await page.getByRole("menuitem", { name: "Use a group of a sign-in provider" }).click();
    await expect(page.getByRole("dialog", { name: "Add a group of a sign-in provider" })).toBeVisible();
    await screenshot(page, "groups-phone-add");
  });
});
