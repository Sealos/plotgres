import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("folders are made, filled by dragging and with the keyboard, and deleted", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(connection, "select 7 as seven", { tags: [unique("tag")] });
    const dashboard = await library.dashboard([{ question }]);
    const [outer, inner] = [unique("Sales"), unique("Italy")];
    await page.goto("/library");
    const filters = page.getByRole("navigation", { name: "Filters" });

    for (const name of [outer, inner]) {
      await page.getByRole("button", { name: "New folder" }).click();
      await page.getByLabel("Name").fill(name);
      await page.getByRole("button", { name: "Create folder" }).click();
      await filters.getByRole("link", { name }).click();
      await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    }
    await expect(page.getByText("This folder is empty")).toBeVisible();

    await page.goto(`/library?search=${encodeURIComponent(question.name)}`);
    await page.getByRole("link", { name: question.name }).dragTo(filters.getByRole("link", { name: outer }));
    await expect(page.getByText(`It is in ${outer} now.`)).toBeVisible();

    // The same for the dashboard, without a pointer.
    await page.getByRole("searchbox").fill(dashboard.name);
    await page.getByRole("checkbox", { name: `Choose ${dashboard.name}` }).press("Space");
    await page.getByRole("button", { name: "Move to a folder" }).press("Enter");
    await page.getByLabel("Folder", { exact: true }).selectOption({ label: `\u2003\u2003${inner}` });
    await page.getByRole("button", { name: "Move", exact: true }).press("Enter");
    await expect(page.getByText(`It is in ${outer} / ${inner} now.`)).toBeVisible();

    // Both are in the outer folder, one of them further inside.
    await page.goto("/library");
    await filters.getByRole("link", { name: outer }).click();
    await expect(page.getByRole("link", { name: question.name })).toBeVisible();
    await expect(page.getByRole("link", { name: dashboard.name })).toBeHidden();
    await screenshot(page, "library-folder");
    await page.getByRole("table").getByRole("link", { name: inner }).click();
    await page.getByRole("button", { name: "More for this folder" }).click();
    await page.getByRole("menuitem", { name: "Delete folder" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete folder" }).click();
    await expect(page.getByRole("heading", { level: 1, name: outer })).toBeVisible();
    await expect(page.getByRole("link", { name: dashboard.name })).toBeVisible();
  });

  test("a list is shared with its folder, its tags and its search", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const [folder, tag] = [unique("Folder"), unique("tag")];
    const { id } = await library.send<{ id: string }>("POST", "/api/folders", { name: folder });
    const [one, two] = [
      await library.question(connection, "select 1", { folder_id: id, tags: [tag] }),
      await library.question(connection, "select 2", { folder_id: id }),
    ];
    await page.goto("/questions");
    const filters = page.getByRole("navigation", { name: "Filters" });
    await filters.getByRole("link", { name: folder }).click();
    await expect(page.getByRole("link", { name: two.name })).toBeVisible();
    await filters.getByRole("link", { name: tag }).click();
    await expect(page.getByRole("link", { name: two.name })).toBeHidden();
    await page.getByRole("searchbox").fill(one.name);
    await expect(page).toHaveURL(/search=/);
    await page.goto(page.url());
    await expect(page.getByRole("searchbox")).toHaveValue(one.name);
    await expect(page.getByRole("link", { name: one.name })).toBeVisible();
    await expect(page.getByRole("link", { name: `Remove the filter ${folder}` })).toBeVisible();
    await expect(page.getByRole("link", { name: `Remove the filter ${tag}` })).toBeVisible();
  });
});
