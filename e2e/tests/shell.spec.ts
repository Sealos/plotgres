import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { chart, listed, unique } from "../library.ts";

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
    // With the pointer too: the number of the key is in the same place.
    await page.getByRole("button", { name: `Close ${second.name}` }).click();
    await expect(tabs(page)).toHaveText([first.name]);
    await page.goBack();
    await expect(tabs(page)).toHaveText([first.name, second.name]);
    await tabs(page).first().click();
    await expect(page.getByText("The first")).toBeVisible();
    await page.keyboard.press("w");
    await expect(page.getByText("The second")).toBeVisible();
    await expect(tabs(page)).toHaveText([second.name]);
    await page.reload();
    await expect(tabs(page)).toHaveText([second.name]);
  });

  test("a click outside closes a dialog, and asks if something was entered", async ({ page }) => {
    await page.goto("/dashboards");
    const dialog = page.getByRole("dialog", { name: "New dashboard" });
    const open = () => page.getByRole("main").getByRole("button", { name: "New dashboard" }).first().click();
    const clickOutside = () => page.mouse.click(5, 5);
    await open();
    await expect(dialog).toBeVisible();
    await clickOutside();
    await expect(dialog).toBeHidden();

    await open();
    const name = dialog.getByLabel("Name", { exact: true });
    await name.fill("Not lost");
    // The end of a selection is no click.
    const box = await name.boundingBox();
    await page.mouse.move((box?.x ?? 0) + 40, (box?.y ?? 0) + 10);
    await page.mouse.down();
    await page.mouse.move(5, 5);
    await page.mouse.up();
    await expect(dialog).toBeVisible();
    await clickOutside();
    const question = page.getByRole("alertdialog", { name: "Close without saving?" });
    await question.getByRole("button", { name: "Cancel" }).click();
    await expect(name).toHaveValue("Not lost");
    await expect(name).toBeFocused();
    await clickOutside();
    await question.getByRole("button", { name: "Close anyway" }).click();
    await expect(dialog).toBeHidden();

    // With a menu open in the dialog, the first click outside closes only the menu.
    await open();
    await dialog.evaluate((element) => {
      const added = document.createElement("div");
      added.popover = "auto";
      added.textContent = "An open menu";
      element.append(added);
      added.showPopover();
    });
    const menu = page.getByText("An open menu");
    await expect(menu).toBeVisible();
    await clickOutside();
    await expect(menu).toBeHidden();
    await expect(dialog).toBeVisible();
    await clickOutside();
    await expect(dialog).toBeHidden();
  });

  test("the hint in the search for tables fits the narrowest pane", async ({ page, library }) => {
    await page.goto(`/questions/new?connection=${(await library.connection({ default_access: "sql" })).id}`);
    const edge = page.getByRole("separator", { name: "Width of the schema" });
    await edge.press("Home");
    await expect(edge).toHaveAttribute("aria-valuenow", "180");
    const room = await page
      .getByRole("searchbox", { name: "Search tables and columns" })
      .evaluate((field: HTMLInputElement) => {
        const pen = document.createElement("canvas").getContext("2d");
        if (pen === null) {
          throw new Error("no canvas");
        }
        pen.font = getComputedStyle(field).font;
        return field.clientWidth - pen.measureText(field.placeholder).width;
      });
    expect(room).toBeGreaterThanOrEqual(0);
  });

  test("the list of questions says more about the one that is pointed at", async ({ page, library }) => {
    const question = await library.question(await library.connection({ default_access: "sql" }), "select 2 as two", {
      name: unique("Preview"),
    });
    await page.goto(listed("questions", question.name));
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
    const question = await library.question(
      await library.connection({ default_access: "sql" }),
      "select 'a' as name, 5 as n",
      chart("bar", "name", "n"),
    );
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
    await page.getByRole("button", { name: "SQL", exact: true }).tap();
    await page.getByRole("button", { name: "Explain", exact: true }).tap();
    await page.getByRole("menuitem", { name: /without running it/ }).tap();
    await expect(page.getByRole("tab", { name: "Plan" })).toBeVisible();
    await expect(editor).toBeHidden();
  });

  test("the keys that work alone can be turned off and on again", async ({ page }) => {
    await page.goto("/dashboards");
    const box = page.getByRole("checkbox", { name: "Keys that work alone" });
    for (const isOn of [false, true]) {
      await page.getByRole("button", { name: "More", exact: true }).tap();
      await page.getByRole("menuitem", { name: "Keyboard" }).tap();
      await box.setChecked(isOn);
      await page.getByRole("button", { name: "Close" }).tap();
    }
  });
});

for (const role of ["administrator", "editor", "viewer"] as const) {
  test.describe(`in a low window, as ${role === "viewer" ? "a" : "an"} ${role}`, () => {
    test.use({ role });

    test("both ends of the bar stay, and every page can be reached", async ({ page }) => {
      await page.goto("/account");
      const bar = page.getByRole("navigation", { name: "Main" });
      const account = page.getByRole("button", { name: /^Account/ });
      // With and without words beside the icons.
      for (const width of [1440, 1280]) {
        for (const height of [360, 520, 600, 640, 720]) {
          await page.setViewportSize({ width, height });
          const size = `${String(width)}×${String(height)}`;
          await expect(account, size).toBeInViewport({ ratio: 1 });
          await expect(page.getByRole("button", { name: "Go to" }), size).toBeInViewport({ ratio: 1 });
          // Only the pages scroll, and only if there is no other way.
          const hidden = await bar.evaluate((list) => list.scrollHeight - list.clientHeight);
          if (height >= 600) {
            expect(hidden, size).toBe(0);
          }
          const links = bar.getByRole("link");
          for (const link of [links.last(), links.first()]) {
            await link.focus();
            await expect(link, size).toBeInViewport({ ratio: 1 });
            const [inside, around] = [await link.boundingBox(), await bar.boundingBox()];
            expect(inside?.y, size).toBeGreaterThanOrEqual(Math.floor(around?.y ?? 0));
            expect((inside?.y ?? 0) + (inside?.height ?? 0), size).toBeLessThanOrEqual(
              Math.ceil((around?.y ?? 0) + (around?.height ?? 0)),
            );
          }
          // The menu and the hint reach out of the bar.
          await account.click();
          await expect(page.getByRole("menuitem", { name: "Sign out" }), size).toBeInViewport({ ratio: 1 });
          await page.keyboard.press("Escape");
          const keyboard = page.getByRole("button", { name: "Keyboard" });
          const [hint, button] = await keyboard.evaluate((element) =>
            [element.querySelector("kbd, span[class*=hint]"), element].map(
              (each) => each?.getBoundingClientRect().right ?? 0,
            ),
          );
          expect(hint, size).toBeGreaterThan(button ?? 0);
          expect(
            await keyboard.evaluate((element) => {
              const clips = [];
              for (
                let above = element.parentElement;
                above !== null && above !== document.body;
                above = above.parentElement
              ) {
                clips.push(getComputedStyle(above).overflowX);
              }
              return clips.every((value) => value === "visible");
            }),
            size,
          ).toBe(true);
        }
      }
    });
  });
}
