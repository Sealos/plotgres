import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, signIn, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { elsewhere } from "../people.ts";

const connectionsOf = async (page: { request: { get: (path: string) => Promise<{ json: () => Promise<unknown> }> } }) =>
  ((await (await page.request.get("/api/connections")).json()) as { connections: { id: string; access: string }[] })
    .connections;

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("a group that you create here gives access, and taking somebody out ends it", async ({
    page,
    library,
    browser,
  }) => {
    test.slow(); // Two people and eight pages, each with its accessibility.
    const connection = await library.connection({ default_access: "none" });
    const editor = await library.user("editor");
    const viewer = await library.user("viewer");
    const name = unique("Sales");
    await using other = await elsewhere(browser);
    await signIn(other.page.request, editor);
    const reaches = async () => (await connectionsOf(other.page)).find(({ id }) => id === connection.id)?.access;
    expect(await reaches()).toBeUndefined();

    await page.goto("/users");
    await page.getByRole("tab", { name: "Groups" }).click();
    await page.getByRole("button", { name: "Add a group" }).click();
    await page.getByRole("menuitem", { name: "Create a group here" }).click();
    await page.getByRole("dialog", { name: "Create a group" }).getByLabel("Name").fill(name);
    await page.getByRole("button", { name: "Create group" }).click();
    await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();

    await page.getByRole("button", { name: "Add people" }).click();
    const dialog = page.getByRole("dialog", { name: `Add people to “${name}”` });
    await dialog.getByRole("searchbox").fill(editor.email);
    await dialog.getByLabel(editor.name, { exact: true }).check();
    await dialog.getByRole("searchbox").fill(viewer.email);
    await dialog.getByLabel(viewer.name, { exact: true }).check();
    await dialog.getByRole("searchbox").fill("");
    await screenshot(page, "people-groups-add", { fullPage: false });
    await dialog.getByRole("button", { name: "Add 2 people" }).click();
    const people = page.getByRole("table", { name: "People in this group" });
    await expect(people.getByRole("row")).toHaveCount(3);

    await page.getByLabel("Connection", { exact: true }).selectOption(connection.name);
    await page.getByLabel("Access", { exact: true }).selectOption("SQL");
    await page.getByRole("button", { name: "Give access" }).click();
    await expect(page.getByRole("table", { name: "What this group gives" })).toContainText(connection.name);
    await expect(page.getByText("Viewers never get more than View.")).toBeVisible();
    await page.reload(); // Without the messages.
    await expect(people).toBeVisible();
    await expect(page.getByLabel("Connection", { exact: true })).toBeVisible();
    await screenshot(page, "people-groups-page");
    await expectAccessible(page, async () => {
      await expect(people).toBeVisible();
    });
    expect(await reaches()).toBe("sql");

    // Where the access comes from is on the pages of the person and of the connection.
    await page.goto(`/users/${editor.id}/access`);
    await expect(page.getByRole("row", { name: new RegExp(`^${connection.name}`) })).toContainText(`Group “${name}”`);
    await expect(page.getByRole("table", { name: `Groups of ${editor.name}` })).toContainText(name);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("table", { name: `Groups of ${editor.name}` })).toBeVisible();
    });
    await screenshot(page, "people-groups-user", { fullPage: false });
    await page.goto(`/connections/${connection.id}/access`);
    await expect(page.getByRole("table", { name: "Groups with access" })).toContainText(name);
    await expect(page.getByRole("table", { name: "People in these groups" })).toContainText(viewer.name);
    await screenshot(page, "people-groups-connection");

    // What runs ends with the group.
    const running = other.page.request.post(`/api/connections/${connection.id}/run`, {
      data: { sql: "SELECT pg_sleep(50)" },
    });
    await expect
      .poll(
        async () =>
          ((await (await other.page.request.get("/api/executions")).json()) as { executions: { status: string }[] })
            .executions[0]?.status,
      )
      .toBe("running");
    await page.goto(`/users/${editor.id}/access`);
    await page.getByRole("button", { name: `Take out of ${name}` }).click();
    await expect(page.getByText(`${editor.name} is not in “${name}” any more.`).first()).toBeVisible();
    expect(await (await running).text()).toContain("query_canceled");
    expect(await reaches()).toBeUndefined();

    await page.goto("/users/groups");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("table", { name: "Groups", exact: true })).toBeVisible();
    });
    await page.getByRole("table", { name: "Groups", exact: true }).getByRole("link", { name, exact: true }).click();
    await page.getByRole("button", { name: "Delete" }).click();
    await expect(page.getByRole("alertdialog")).toContainText(
      "1 person immediately loses the access that only this group gives",
    );
    await page.getByRole("button", { name: "Delete group" }).click();
    await expect(page).toHaveURL(/\/users\/groups$/);
    await page.goto("/activity/audit");
    await expect(page.getByText(`Deleted the group ${name}`).first()).toBeVisible();
    await expect(page.getByText(`Took ${viewer.name} out of a group`).first()).toBeVisible();
    await screenshot(page, "people-groups-audit");
  });
});

test.describe("on a phone, as an administrator", () => {
  test.use({ role: "administrator", viewport: { width: 375, height: 740 } });

  test("the pages of groups fit", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "none" });
    const user = await library.user("editor");
    const { id } = await library.send<{ id: string }>("POST", "/api/people-groups", {
      name: unique("Everyone who works in the warehouse"),
    });
    await library.send("POST", `/api/people-groups/${id}/members`, { user_ids: [user.id] });
    await library.send("PUT", `/api/people-groups/${id}/connections/${connection.id}`, { access: "explore" });
    for (const [path, name] of [
      ["/users/groups", "list"],
      [`/users/groups/${id}`, "page"],
      [`/users/${user.id}/access`, "user"],
      [`/connections/${connection.id}/access`, "connection"],
    ] as const) {
      await page.goto(path);
      await expect(
        page.getByText("Everyone who works in the warehouse").filter({ visible: true }).first(),
      ).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth), path).toBeLessThanOrEqual(375);
      await screenshot(page, `people-groups-phone-${name}`);
    }
  });
});
