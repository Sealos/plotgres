import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { chart, unique } from "../library.ts";

const tabs = (page: Page) => page.getByRole("navigation", { name: "Open" }).getByRole("link");

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("open tabs, the keyboard and the search lead from one thing to another", async ({ page, library }) => {
    const first = await library.dashboard([{ body: "The first" }]);
    const second = await library.dashboard([{ body: "The second" }]);
    await page.goto(`/dashboards/${first.id}`);
    await expect(page.getByText("The first")).toBeVisible();
    await page.keyboard.press("ControlOrMeta+k");
    await page.keyboard.type(second.name);
    await page.keyboard.press("Enter");
    await expect(page.getByText("The second")).toBeVisible();
    await expect(tabs(page)).toHaveText([first.name, second.name]);
    await page.keyboard.press("1");
    await expect(page.getByText("The first")).toBeVisible();
    await page.keyboard.press("w");
    await expect(page.getByText("The second")).toBeVisible();
    await expect(tabs(page)).toHaveText([second.name]);
    await page.reload();
    await expect(tabs(page)).toHaveText([second.name]);
  });

  test("the list of questions says more about the one that is pointed at", async ({ page, library }) => {
    const question = await library.question(await library.connection({ default_access: "sql" }), "select 2 as two", { name: unique("Preview") });
    await page.goto("/questions");
    // The tab is the title of the page, so its name is not cut where there is room.
    const name = page.getByRole("navigation", { name: "Open" }).getByText("Questions", { exact: true });
    await expect.poll(() => name.evaluate((text) => text.scrollWidth - text.clientWidth)).toBe(0);
    const preview = page.getByRole("complementary", { name: "Preview" });
    await page.getByRole("link", { name: question.name }).hover();
    await expect(preview.getByLabel("SQL")).toHaveText("select 2 as two");
    await screenshot(page, "questions-preview");
  });
});

test.describe("on a phone", () => {
  test.use({ role: "editor", viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test("a query and its result take turns", async ({ page, library }) => {
    const question = await library.question(await library.connection({ default_access: "sql" }), "select 'a' as name, 5 as n", chart("bar", "name", "n"));
    await page.goto(`/questions/${question.id}`);
    const editor = page.getByRole("textbox", { name: /^SQL of/ });
    const drawing = page.getByRole("list", { name: /^Bar chart/ });
    await expect(drawing).toBeVisible();
    await expect(editor).toBeHidden();
    await page.getByRole("button", { name: "SQL", exact: true }).tap();
    await expect(editor).toBeVisible();
    await expect(drawing).toBeHidden();
    await page.getByRole("button", { name: "Run", exact: true }).tap();
    await expect(drawing).toBeVisible();
    await screenshot(page, "phone-question");
  });
});
