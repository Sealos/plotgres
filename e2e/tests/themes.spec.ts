import { readFile, writeFile } from "node:fs/promises";

import type { Page } from "@playwright/test";

import type { Account } from "../environment.ts";
import { expect, screenshot, signIn, test } from "../fixtures.ts";
import { chart, unique } from "../library.ts";
import { elsewhere, signInOnPage } from "../people.ts";

const accents = { butter: "#fbe38e", fjord: "#a8d1f7" };

/** The accent of the page now, which is the same in light and dark. The build writes that in two ways. */
const accentOf = (page: Page) => page.evaluate(() => /#\w{6}/.exec(getComputedStyle(document.documentElement).getPropertyValue("--color-accent"))?.[0]);
const expectAccent = (page: Page, accent: string) => expect.poll(() => accentOf(page)).toBe(accent);
const themes = (page: Page) => page.getByRole("list", { name: "Themes" });

async function open(page: Page, person: Account) {
  await signIn(page.context().request, person);
  await page.goto("/account");
  await expect(themes(page)).toBeVisible();
}

test("a theme follows the person, and nobody else sees it", async ({ page, browser, library, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  browserErrors.expect(/status of 404 .*public\/dashboard/); // There is no such link.
  const [ada, bo] = [await library.user("viewer"), await library.user("viewer")];
  await signIn(page.context().request, ada);
  await page.goto("/dashboards");
  await page.getByRole("button", { name: /^Account/ }).click();
  await page.getByRole("menuitem", { name: "Colour themes" }).click();
  await expect(page.getByRole("region", { name: "Appearance" })).toBeInViewport();
  await expect(themes(page).getByRole("button", { name: "Butter", pressed: true })).toBeVisible();
  // Nothing is set for the default, so the page is as it always was.
  expect(await page.evaluate(() => document.documentElement.getAttribute("style") ?? "")).toBe("");

  await themes(page).getByRole("button", { name: "Fjord", exact: true }).focus();
  await page.keyboard.press("Enter");
  await expect(themes(page).getByRole("button", { name: "Fjord", pressed: true })).toBeFocused();
  await expectAccent(page, accents.fjord);
  await screenshot(page, "appearance", { fullPage: false });

  // The next page has the colours before the server says who is signed in.
  let answer: () => void = () => undefined;
  const asked = new Promise<void>((resolve) => { answer = resolve; });
  await page.route("/api/account", async (route) => {
    await asked;
    await route.continue();
  });
  await page.goto("/dashboards");
  await expect(page.getByText("Opening Plotgres")).toBeAttached();
  expect(await accentOf(page)).toBe(accents.fjord);
  answer();
  await expect(page.getByRole("heading", { name: "Dashboards", level: 1 })).toBeAttached();
  await expectAccent(page, accents.fjord);
  await page.unroute("/api/account");

  await using other = await elsewhere(browser);
  await other.page.goto("/");
  await expectAccent(other.page, accents.butter);
  await signInOnPage(other.page, ada.email, ada.password);
  await expectAccent(other.page, accents.fjord);

  // A public link has its own colours, also for somebody who is signed in.
  await page.goto("/shared#nothing");
  await expect(page.getByRole("heading")).toBeVisible();
  await expectAccent(page, accents.butter);

  await page.goto("/dashboards");
  await expectAccent(page, accents.fjord);
  await page.getByRole("button", { name: /^Account/ }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page.getByRole("heading", { name: "Sign in" })).toBeVisible();
  await expectAccent(page, accents.butter);
  await page.reload();
  await expectAccent(page, accents.butter);
  await signInOnPage(page, bo.email, bo.password);
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
  await expectAccent(page, accents.butter);
});

/** Opens the menu of an own theme. Until it is there, a click on an item can scroll the page, and close it by that. */
async function openMenu(page: Page, name: string) {
  await themes(page).getByRole("button", { name: `More about ${name}` }).click();
  await expect(page.getByRole("menuitem", { name: "Change", exact: true })).toBeFocused();
}

test("somebody makes a theme, and another person imports it", async ({ page, browser, library }, testInfo) => {
  const name = "Sea & <b>land</b>";
  await open(page, await library.user("editor"));
  await page.getByRole("button", { name: "New theme" }).click();
  const editor = page.getByRole("dialog", { name: "New theme" });
  await expect(editor.getByLabel("Name")).toBeFocused();
  await editor.getByLabel("Name").fill(name);
  await editor.getByLabel("Accent", { exact: true }).fill("#ff8800");
  await expect(editor.getByText(/looks like the colour of warnings/)).toBeVisible();
  await editor.getByLabel("Accent", { exact: true }).fill("#0c7a8a");
  await expect(editor.getByText(/looks like the colour of warnings/)).toHaveCount(0);
  await editor.getByLabel("Background tint", { exact: true }).fill("#d5e8ea");
  await editor.getByLabel("Left bar: pick a colour").fill("#0b3a42");
  await expect(editor.getByLabel("Left bar", { exact: true })).toHaveValue("#0b3a42");
  await screenshot(page, "theme-editor", { fullPage: false });
  await editor.getByLabel("Name").press("Enter");
  await expect(editor).toBeHidden();
  await expect(themes(page).getByRole("button", { name, pressed: true })).toBeVisible();
  await expectAccent(page, "#0c7a8a");

  await openMenu(page, name);
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("menuitem", { name: "Save as file" }).click()]);
  expect(download.suggestedFilename()).toBe("sea-b-land-b.plotgres-theme.json");
  const file = testInfo.outputPath("theme.json");
  await download.saveAs(file);

  await using other = await elsewhere(browser);
  await open(other.page, await library.user("viewer"));
  await other.page.getByRole("button", { name: "Import" }).click();
  const importing = other.page.getByRole("dialog", { name: "Import a theme" });
  const wrong = testInfo.outputPath("wrong.json");
  await writeFile(wrong, (await readFile(file, "utf8")).replace("#0b3a42", "red"));
  await importing.getByLabel(/^File/).setInputFiles(wrong);
  await importing.getByRole("button", { name: "Look at it" }).click();
  await expect(importing.getByText("The field “rail” must be a colour")).toBeVisible();
  await importing.getByLabel(/^File/).setInputFiles(file);
  await expect(importing.getByLabel("Theme as JSON")).toHaveValue(/#0b3a42/);
  await importing.getByRole("button", { name: "Look at it" }).click();
  await expect(importing.getByRole("img", { name: /^Preview/ })).toBeVisible();
  await importing.getByRole("button", { name: "Save theme" }).click();
  await expect(themes(other.page).getByRole("button", { name, pressed: true })).toBeVisible();

  await openMenu(other.page, name);
  await other.page.getByRole("menuitem", { name: "Delete" }).click();
  await other.page.getByRole("button", { name: "Delete theme" }).click();
  await expect(themes(other.page).getByRole("button", { name: "Butter", pressed: true })).toBeVisible();
  // The button that opened the dialog is gone.
  await expect(other.page.getByRole("region", { name: "Appearance" })).toBeFocused();
  await expectAccent(other.page, accents.butter);
});

test("a chart follows a theme that was chosen elsewhere", async ({ page, library }) => {
  const person = await library.user("viewer");
  const connection = await library.connection({ default_access: "view" });
  const months = await library.question(connection, "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12",
    { name: unique("Revenue by month"), ...chart("line", "month", "revenue") });
  const dashboard = await library.dashboard([{ question: months, title: "Revenue" }], { name: unique("Sales") });
  await signIn(page.context().request, person);
  await page.goto(`/dashboards/${dashboard.id}`);
  const drawing = page.getByRole("img", { name: /^Line chart/ });
  await expect(drawing).toBeVisible();
  const picture = () => drawing.evaluate((element) => element.querySelector("canvas")?.toDataURL());
  // It is complete once two pictures in a row are the same.
  let before = await picture();
  await expect.poll(async () => {
    const last = before;
    before = await picture();
    return before !== undefined && before === last;
  }).toBe(true);
  expect((await page.request.put("/api/account/themes/chosen", { data: { ready: "ink" } })).status()).toBe(200);
  // As if the window got the focus again.
  await page.evaluate(() => { window.dispatchEvent(new Event("focus")); });
  await expectAccent(page, "#2b2b2b");
  await expect.poll(async () => (await picture()) !== before).toBe(true);
});
