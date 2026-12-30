import { accounts } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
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
      await page.getByLabel("Name", { exact: true }).fill(name);
      await page.getByRole("button", { name: "Create folder" }).click();
      await filters.getByRole("link", { name }).click();
      await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    }
    await expect(page.getByText("This folder is empty")).toBeVisible();

    await page.goto(`/library?search=${encodeURIComponent(question.name)}`);
    await page.getByRole("link", { name: question.name }).dragTo(filters.getByRole("link", { name: outer }));
    await expect(page.getByText(`It is in ${outer} now.`).first()).toBeVisible();

    // The same for the dashboard, without a pointer.
    await page.getByRole("searchbox").fill(dashboard.name);
    await page.getByRole("checkbox", { name: `Choose ${dashboard.name}` }).press("Space");
    await page.getByRole("button", { name: "Move to a folder" }).press("Enter");
    await page.getByLabel("Folder", { exact: true }).selectOption({ label: `\u2003\u2003${inner}` });
    await page.getByRole("button", { name: "Move", exact: true }).press("Enter");
    await expect(page.getByText(`It is in ${outer} / ${inner} now.`).first()).toBeVisible();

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
    // A link of the list is dropped on a folder without any help of the page.
    await page
      .getByRole("table")
      .getByRole("link", { name: one.name })
      .dragTo(filters.getByRole("link", { name: folder }));
    await expect(page.getByText(`It is in ${folder} now.`).first()).toBeVisible();
    await page.getByRole("searchbox").fill(one.name);
    await expect(page).toHaveURL(/search=/);
    await page.goto(page.url());
    await expect(page.getByRole("searchbox")).toHaveValue(one.name);
    await expect(page.getByRole("link", { name: one.name })).toBeVisible();
    await expect(page.getByRole("link", { name: `Remove the filter ${folder}` })).toBeVisible();
    await expect(page.getByRole("link", { name: `Remove the filter ${tag}` })).toBeVisible();
  });

  test("a private question is seen by nobody else until it is shared for a dashboard", async ({
    page,
    library,
    browser,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 404/);
    const connection = await library.connection({ default_access: "sql" });
    const dashboard = await library.dashboard([]);
    const name = unique("Draft");
    await page.goto(`/questions/new?connection=${connection.id}`);
    await page.getByRole("textbox", { name: /^SQL of/ }).fill("select 7 as seven");
    await page.keyboard.press("ControlOrMeta+s");
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name").fill(name);
    await dialog.getByLabel("Folder").selectOption("personal");
    await dialog.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/questions\/[0-9a-f-]{36}$/);
    const address = page.url();

    const other = await browser.newContext({ storageState: signedOut });
    await signIn(other.request, accounts.viewer);
    const colleague = await other.newPage();
    await colleague.goto(address);
    await expect(colleague.getByRole("heading", { name: "Not found" })).toBeVisible();

    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Add question" }).first().click();
    await dialog.getByRole("searchbox").fill(name);
    await dialog.getByRole("checkbox", { name }).check();
    await dialog.getByRole("button", { name: "Add 1 question" }).click();
    await expect(dialog.getByText("is in your personal folder")).toBeVisible();
    await screenshot(page, "library-share-question");
    await dialog.getByRole("button", { name: "Share and add it" }).click();
    await expect(page.getByRole("region", { name })).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
    await colleague.goto(address);
    await expect(colleague.getByRole("heading", { level: 1, name })).toBeVisible();
    await other.close();
  });

  test("a deleted question comes back from the archive, and an editor sees which dashboards a change concerns", async ({
    page,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 404/);
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(connection, "select 7 as seven");
    const dashboard = await library.dashboard([{ question, title: "Seven" }]);
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("textbox", { name: /^SQL of/ }).click();
    await page.keyboard.type("-- note ");
    await expect(
      page.getByText(`1 dashboard shows this question, and what you change once you save it: ${dashboard.name}.`),
    ).toBeVisible();
    await page.getByRole("button", { name: "More for this question" }).click();
    await page.getByRole("menuitem", { name: "Discard changes" }).click();
    await page.getByRole("button", { name: "More for this question" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await expect(page.getByRole("alertdialog").getByText(`Dashboard: ${dashboard.name}`)).toBeVisible();
    await screenshot(page, "delete-names-dependents");
    await page.getByRole("button", { name: "Delete question" }).click();
    await expect(page).toHaveURL(/\/questions$/);
    await screenshot(page, "delete-undo");
    await page.getByRole("button", { name: "Undo" }).click();
    await page.getByRole("button", { name: "Open", exact: true }).click();
    await expect(page.getByRole("textbox", { name: /^SQL of/ })).toBeVisible();
    await library.send("DELETE", `/api/questions/${question.id}`);

    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("region", { name: "Question in the archive" })).toBeVisible();
    await page.goto(`/library?view=archive&search=${encodeURIComponent(question.name)}`);
    await page.getByRole("checkbox", { name: `Choose ${question.name}` }).check();
    await screenshot(page, "library-archive");
    await page.getByRole("button", { name: `Restore ${question.name}` }).click();
    await expect(page.getByText("Nothing found")).toBeVisible();
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("region", { name: "Seven" }).getByText("7", { exact: true })).toBeVisible();
  });

  test("a question is found by its SQL, and marked as a favourite", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const comment = unique("needle")
      .replaceAll(/[^a-z0-9]/g, "")
      .replaceAll(/[0-9]/g, (digit) => "ghijklmnop".charAt(Number(digit)));
    const question = await library.question(connection, `select 7 as seven -- ${comment}`);
    await page.goto("/library");
    await page.getByRole("searchbox").fill(comment);
    await expect(page.getByRole("link", { name: question.name })).toBeVisible();
    // Two letters are swapped.
    await page
      .getByRole("searchbox")
      .fill(`${comment.slice(0, 2)}${comment.charAt(3)}${comment.charAt(2)}${comment.slice(4)}`);
    await expect(page.getByRole("link", { name: question.name })).toBeVisible();
    await page.getByRole("button", { name: `Actions for ${question.name}` }).click();
    await page.getByRole("menuitem", { name: "Add to favourites" }).click();
    await page.getByRole("navigation", { name: "Filters" }).getByRole("link", { name: "Favourites" }).click();
    await expect(page.getByRole("heading", { level: 1, name: "Favourites" })).toBeVisible();
    await expect(page.getByRole("link", { name: question.name })).toBeVisible();
    await page.keyboard.press("ControlOrMeta+k");
    await page.getByRole("combobox", { name: "Go to" }).fill(comment);
    await expect(page.getByRole("option", { name: question.name })).toBeVisible();
  });
});
