import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { development } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

const about = [
  "# How to read this",
  "Only **paid** orders count, see [the other tab](/dashboards) or [our handbook](https://example.com).",
  "",
  "## Rules",
  "1. Returns are *not* here",
  "2. Each month ends in UTC",
  "",
  "- The column is `revenue`",
  "- <b>Not bold</b>",
].join("\n");

async function sales(library: Library, changes: object = {}) {
  const connection = await library.connection();
  const months = await library.question(
    connection,
    "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12",
    { name: "Revenue by month", ...chart("line", "month", "revenue") },
  );
  const cities = await library.question(
    connection,
    "select country, count(*) as customers from customers group by 1 order by 2 desc, 1 limit 5",
    { name: "Customers by country" },
  );
  return library.dashboard(
    [
      { question: months, tab: "Revenue", width: 8, height: 6 },
      { body: about, tab: "Revenue", x: 8, width: 4, height: 6 },
      { question: cities, tab: "Customers", width: 12, height: 5 },
    ],
    { name: unique("Sales"), tabs: [{ name: "Revenue" }, { name: "Customers" }], ...changes },
  );
}

const ran = (page: Page) => {
  const cards: string[] = [];
  page.on("request", (request) => {
    if (/\/cards\/[^/]+\/run$/.test(request.url())) {
      cards.push(request.url());
    }
  });
  return cards;
};

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("only the open tab asks the database, and the address has it", async ({ page, library }) => {
    const dashboard = await sales(library);
    const cards = ran(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    await expect(page.getByRole("heading", { name: "How to read this" })).toBeVisible();
    await expect(page.getByText("<b>Not bold</b>")).toBeVisible();
    // While developing, React does everything twice at first.
    expect(new Set(cards).size).toBe(1);
    expect(cards).toHaveLength(development ? 2 : 1);
    await screenshot(page, "dashboard-tabs");
    await expectAccessible(page, async () => {
      await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    });

    const seen = cards.length;
    await page.getByRole("tab", { name: "Revenue" }).focus();
    await page.keyboard.press("ArrowRight");
    await expect(card(page, "Customers by country").getByRole("gridcell").first()).toBeVisible();
    expect(cards.length).toBe(seen + 1);
    await page.reload();
    await expect(page.getByRole("tab", { name: "Customers" })).toHaveAttribute("aria-selected", "true");
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(card(page, "Customers by country").getByRole("gridcell").first()).toBeVisible();
    await screenshot(page, "dashboard-tabs-phone");
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  });

  test("tabs are added and removed, and cards move between them", async ({ page, library }) => {
    const question = await library.question(await library.connection(), "select 7 as seven");
    const dashboard = await library.dashboard([
      { question, title: "First" },
      { question, title: "Second", x: 6 },
    ]);
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Add tab" }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("Name of the new tab").fill("Details");
    await screenshot(page, "dashboard-add-tab");
    await dialog.getByRole("button", { name: "Add tab" }).click();
    await expect(page.getByText("No cards yet")).toBeVisible();
    await page.getByRole("button", { name: "Add text" }).click();
    await page.getByLabel("Text", { exact: true }).fill(about);
    await expect(page.getByRole("region", { name: "Preview" }).getByRole("heading", { name: "Rules" })).toBeVisible();
    await screenshot(page, "dashboard-text-dialog");
    await page.getByRole("dialog").getByRole("button", { name: "Add text" }).click();

    await page.getByRole("tab", { name: "Overview" }).click();
    await page.getByRole("button", { name: "More for Second" }).click();
    await page.getByRole("menuitem", { name: "Details" }).click();
    await expect(card(page, "Second")).toHaveCount(0);
    await page.getByRole("tab", { name: "Details" }).click();
    await expect(card(page, "Second").getByText("7", { exact: true })).toBeVisible();
    await screenshot(page, "dashboard-edit-tabs");
    // They are still there after a reload.
    await page.reload();
    await page.getByRole("tab", { name: "Details" }).click();
    await expect(card(page, "Second").getByText("7", { exact: true })).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
    // The tab that was open stays open.
    await expect(card(page, "Second").getByText("7", { exact: true })).toBeVisible();

    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "More for the tab Details" }).click();
    await page.getByRole("menuitem", { name: "Remove" }).click();
    await page.getByRole("button", { name: "Move them to Overview" }).click();
    await expect(card(page, "Second")).toBeVisible();
    await expect(card(page, "First")).toBeVisible();
  });

  test("a tablet shows the name of the dashboard and all of its texts", async ({ page, library }) => {
    await page.setViewportSize({ width: 820, height: 1180 });
    const connection = await library.connection();
    const question = await library.question(connection, "select count(*) as orders from orders", {
      name: unique("The orders of all shops in every country that we deliver to"),
    });
    const long = "What these numbers are about, and what they leave out. ".repeat(8);
    const dashboard = await library.dashboard(
      [
        { body: long, width: 12, height: 1 },
        { question, y: 1, width: 4 },
        { body: long, title: "More", x: 4, y: 1, width: 3 },
      ],
      { name: unique("Coffee and tea") },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    const tab = page.getByRole("navigation", { name: "Open" }).getByRole("link", { name: dashboard.name });
    const isWhole = async () =>
      tab.evaluate((link) => {
        const name = link.querySelector("span");
        return name !== null && name.scrollWidth <= name.clientWidth;
      });
    await expect(page.getByRole("complementary", { name: "List" })).toHaveCount(0);
    await expect.poll(isWhole).toBe(true);
    for (const name of ["Text", "More"]) {
      const text = page.getByRole("region", { name, exact: true });
      await expect
        .poll(
          () =>
            text.evaluate((region) => {
              const content = region.querySelector(":scope > div");
              return content === null ? Infinity : content.scrollHeight - content.clientHeight;
            }),
          { message: name },
        )
        .toBeLessThanOrEqual(1);
    }
    await screenshot(page, "dashboard-tablet");
    // Whoever wants the list keeps it, and can still read the name. The menu has what there is no room for.
    await page.getByRole("button", { name: "Show the list" }).click();
    await page.reload();
    await expect(page.getByRole("complementary", { name: "List" })).toBeVisible();
    await expect.poll(async () => (await tab.boundingBox())?.width ?? 0).toBeGreaterThan(110);
    await expect(page.getByRole("button", { name: "Share", exact: true })).toBeHidden();
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await page.getByRole("menuitem", { name: "Share" }).click();
    await expect(page.getByRole("dialog")).toBeVisible();
  });

  test("a screen on the wall has no menus, and says when the connection is lost", async ({
    page,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/ERR_INTERNET_DISCONNECTED|Failed to load resource/);
    const dashboard = await sales(library, { refresh_seconds: 10 });
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await page.getByRole("menuitem", { name: "Full screen" }).click();
    await expect(page).toHaveURL(/\/screen$/);
    await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    await expect(page.getByRole("navigation")).toHaveCount(0);
    await expect(page.getByRole("button", { name: "Share" })).toHaveCount(0);
    await expect(page.getByText(/^Updated .*, every 10 seconds$/)).toBeVisible();
    await screenshot(page, "dashboard-screen");
    await page.context().setOffline(true);
    await expect(page.getByText(/^The connection is lost\. These numbers are from/)).toBeVisible();
    await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    await screenshot(page, "dashboard-screen-lost");
    await page.context().setOffline(false);
    await expect(page.getByText(/^Updated .*, every 10 seconds$/)).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(page).not.toHaveURL(/\/screen/);
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
  });

  test("the page for the wall works by its address", async ({ page, library }) => {
    const dashboard = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}/screen`);
    await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    await expectAccessible(page, async () => {
      await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    });
    await page.keyboard.press("Escape");
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
  });

  test("a dashboard is copied, and the copy opens", async ({ page, library }) => {
    const dashboard = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await page.getByRole("menuitem", { name: "Make a copy" }).click();
    const name = unique("My sales");
    await page.getByLabel("Name", { exact: true }).fill(name);
    await screenshot(page, "dashboard-copy");
    await page.getByRole("button", { name: "Make a copy" }).click();
    await expect(page.getByText(`${name} is a dashboard of its own.`).first()).toBeVisible();
    await expect(page.getByRole("heading", { name, level: 1 })).toBeAttached();
    await expect(card(page, "Revenue by month").getByRole("img")).toBeVisible();
    await expect(page.getByRole("tab", { name: "Customers" })).toBeVisible();
  });
});
