import type { Locator, Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const orders = { alias: "orders", schema: "public", table: "orders" };
const customers = {
  type: "inner",
  left_alias: "orders",
  alias: "customers",
  schema: "public",
  table: "customers",
  left_columns: ["customer_id"],
  right_columns: ["id"],
};
const monthly = {
  source: orders,
  columns: [{ alias: "orders", column: "ordered_at", time_bucket: "month" }, { aggregate: "count" }],
  sorts: [{ column: 0 }],
};
const byCountry = {
  source: orders,
  joins: [customers],
  columns: [{ alias: "customers", column: "country" }, { aggregate: "count" }],
  sorts: [{ column: 1, descending: true }],
  row_limit: 6,
  filters: [{ alias: "customers", column: "country", operator: "in", parameter: "countries" }],
};
const countries = {
  name: "countries",
  label: "Countries",
  type: "text",
  default_value: null,
  multiple: true,
  required: false,
};
const land = { name: "land", label: "Country", type: "text", default_value: null, multiple: true };

/** Two cards: orders by month, which do what every card does, and by country, which filter the page. */
async function sales(library: Library, changes: object = {}) {
  const connection = await library.connection({ default_access: "explore" });
  const months = await library.built(connection, monthly, {
    name: "Orders by month",
    ...chart("line", "ordered_at_month", "count"),
  });
  const lands = await library.built(connection, byCountry, {
    name: "Orders by country",
    parameters: [countries],
    ...chart("bar", "country", "count"),
  });
  const dashboard = await library.dashboard(
    [
      { question: months, width: 7, height: 6 },
      {
        question: lands,
        x: 7,
        width: 5,
        height: 6,
        mappings: [{ parameter: "countries", filter: "land" }],
        click: { kind: "filter", values: [{ column: "country", filter: "land" }] },
      },
    ],
    { name: unique("Shop"), filters: [land], ...changes },
  );
  return { connection, months, lands, dashboard };
}

/** Presses the middle of a line chart. The mark there is a few pixels wide, so the part is the one that is nearest. */
async function pressMiddle(canvas: Locator) {
  const box = await canvas.boundingBox();
  await canvas.click({ position: { x: (box?.width ?? 0) / 2, y: (box?.height ?? 0) / 2 } });
}

/**
 * Moves fingers over the page, from where `at` says that they are at 0 to where they are at 1. The gestures that Chromium makes
 * by itself have no movement in some of its versions, and then scroll no page at all.
 */
async function moveFingers(page: Page, steps: number, at: (part: number) => { x: number; y: number }[]) {
  const browser = await page.context().newCDPSession(page);
  // More than one finger needs a number for each.
  const send = (type: "touchStart" | "touchMove" | "touchEnd", touchPoints: { x: number; y: number }[]) =>
    browser.send("Input.dispatchTouchEvent", { type, touchPoints: touchPoints.map((point, id) => ({ ...point, id })) });
  await send("touchStart", at(0));
  for (let step = 1; step <= steps; step++) {
    await send("touchMove", at(step / steps));
  }
  await send("touchEnd", []);
  await browser.detach();
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a click on a chart shows the rows behind a month, and the month by day", async ({ page, library }) => {
    const { connection, dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    const months = card(page, "Orders by month");
    const canvas = months.getByRole("img");
    await expect(canvas).toBeVisible();
    await pressMiddle(canvas);
    const menu = page.getByRole("menu", { name: /^Drill down into / });
    await expect(menu.getByRole("menuitem", { name: "Show by day" })).toBeVisible();
    await expect(menu.getByRole("menuitem", { name: "Split by status" })).toBeVisible();
    await screenshot(page, "click-next-steps");

    const name = await menu.getAttribute("aria-label");
    const month = new Date(`${name?.replace("Drill down into ", "") ?? ""} 1 UTC`.replace(/^(\w+) (\d+) 1/, "$1 1 $2"))
      .toISOString()
      .slice(0, 10);
    const [, expected = ""] = (
      await library.export(
        connection,
        `select count(*) from orders where ordered_at >= '${month}' and ordered_at < '${month}'::date + interval '1 month'`,
      )
    )
      .trim()
      .split("\n");
    await menu.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    const rows = page.getByRole("dialog", { name: /^The rows behind / });
    await expect(
      rows.getByText(
        new RegExp(`^${Number(expected) > 1000 ? "1,000" : Number(expected).toLocaleString("en")} rows, 7 columns`),
      ),
    ).toBeVisible();
    await screenshot(page, "click-rows");
    // On a phone, the wide table scrolls by itself, and what is around it stays in view.
    const size = page.viewportSize();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect
      .poll(() =>
        rows.evaluate(
          (dialog) =>
            [...dialog.querySelectorAll("*")].filter(
              (part) =>
                part.scrollWidth > part.clientWidth + 1 &&
                ["auto", "scroll"].includes(getComputedStyle(part).overflowX) &&
                part.querySelector("p, h2") !== null,
            ).length,
        ),
      )
      .toBe(0);
    await page.setViewportSize(size ?? { width: 1280, height: 800 });
    await rows.getByRole("button", { name: "Close" }).last().click();

    await pressMiddle(canvas);
    await menu.getByRole("menuitem", { name: "Show by day" }).click();
    await expect(page).toHaveURL(/\/questions\/build\?/);
    await expect(page.getByRole("img", { name: /^Bar chart of .* with (28|29|30|31) points/ })).toBeVisible();
    await screenshot(page, "click-by-day");
    await page.goBack();
    await expect(months.getByRole("img")).toBeVisible();
  });

  test("the keyboard goes through the parts of a chart", async ({ page, library }) => {
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    const parts = card(page, "Orders by month").getByRole("application");
    await parts.focus();
    await page.keyboard.press("ArrowRight");
    await expect(parts.getByRole("status")).toHaveText(/^Jul.* 2024: /);
    await page.keyboard.press("End");
    await page.keyboard.press("Enter");
    const menu = page.getByRole("menu", { name: "Drill down into Jun 2026" });
    await expect(menu.getByRole("menuitem", { name: "Show the rows behind it" })).toBeFocused();
    // The others come with the answer of the server. Until then, there is nowhere to go.
    await expect(menu.getByRole("menuitem", { name: "Show by day" })).toBeVisible();
    await page.keyboard.press("ArrowDown");
    await expect(menu.getByRole("menuitem", { name: "What changed?" })).toBeFocused();
    await page.keyboard.press("ArrowDown");
    await expect(menu.getByRole("menuitem", { name: "Show by day" })).toBeFocused();
    await expectAccessible(page, async () => {
      await expect(card(page, "Orders by month").getByRole("img")).toBeVisible();
    });
    await page.reload();
    await parts.focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Enter");
    await page.keyboard.press("Escape");
    await expect(menu).toBeHidden();
    await expect(parts).toBeFocused();
  });

  test("an editor chooses that a click filters the dashboard", async ({ page, library }) => {
    const { connection, dashboard } = await sales(library, { filters: [land] });
    await page.goto(`/dashboards/${dashboard.id}`);
    const italy = card(page, "Orders by country").getByRole("button", { name: /^IT: .* Filter by this$/ });
    await italy.focus();
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\?land=IT$/);
    await expect(card(page, "Orders by country").getByRole("listitem")).toHaveCount(1);
    await expect(italy).toBeFocused();
    await screenshot(page, "click-filtered");
    await italy.click();
    await expect(page).toHaveURL(new RegExp(`${dashboard.id}$`));

    const written = await library.question(
      connection,
      "select country, count(*) as people from customers where country = {{country}} group by 1",
      {
        name: unique("People of a country"),
        parameters: [{ name: "country", label: "Country", type: "text", default_value: null, required: true }],
      },
    );
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await page.getByRole("button", { name: "More for Orders by country" }).click();
    await page.getByRole("menuitem", { name: "What a click does" }).click();
    const dialog = page.getByRole("dialog", { name: "What a click on Orders by country does" });
    await dialog.getByLabel("A click on a bar, a point or a cell").selectOption({ label: "Open a question" });
    await dialog.getByRole("button", { name: "Question: Choose a question" }).click();
    await page.getByRole("dialog", { name: "Search questions" }).getByRole("combobox").fill(written.name);
    await page.getByRole("option", { name: written.name }).click();
    await dialog.getByLabel("Parameter Country").selectOption("country");
    await screenshot(page, "click-settings");
    await dialog.getByRole("button", { name: "Apply" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await card(page, "Orders by country").getByRole("button", { name: /^IT: / }).click();
    await expect(page).toHaveURL(new RegExp(`/questions/${written.id}\\?country=IT$`));
    await expect(page.getByLabel(/^Country/)).toHaveValue("IT");
  });

  test("the area below a line and the line itself can be pressed", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const area = await library.built(connection, monthly, {
      name: "Area",
      ...chart("area", "ordered_at_month", "count"),
    });
    const dashboard = await library.dashboard([{ question: area, width: 8, height: 6 }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    const canvas = card(page, "Area").getByRole("img");
    await expect(canvas).toBeVisible();
    const box = await canvas.boundingBox();
    // From far above the line to deep inside of the area, in small steps that cross the line.
    for (const part of [0.1, 0.3, 0.35, 0.4, 0.45, 0.6, 0.85]) {
      await canvas.click({ position: { x: (box?.width ?? 0) / 2, y: (box?.height ?? 0) * part } });
      await expect(
        page
          .getByRole("menu", { name: /^Drill down into / })
          .getByRole("menuitem")
          .first(),
      ).toBeFocused();
      await page.keyboard.press("Escape");
      await expect(page.getByRole("menu", { name: /^Drill down into / })).toHaveCount(0);
    }
  });

  test("a cell of a table and of a pivot table lead further on the page of a question", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const definition = {
      source: orders,
      joins: [customers],
      columns: [
        { alias: "customers", column: "country" },
        { alias: "orders", column: "status" },
        { aggregate: "count" },
      ],
    };
    const pivot = await library.built(connection, definition, {
      name: unique("Orders by status"),
      visualization: {
        type: "pivot",
        x_column: "country",
        group_column: "status",
        series: [{ column: "count", label: "" }],
      },
    });
    const [, expected = ""] = (
      await library.export(
        connection,
        "select count(*) from orders join customers on customers.id = customer_id where country = 'IT' and status = 'returned'",
      )
    )
      .trim()
      .split("\n");
    await page.goto(`/questions/${pivot.id}`);
    await page.getByRole("button", { name: `IT, returned: ${expected}. Drill down` }).click();
    const menu = page.getByRole("menu", { name: "Drill down into IT, returned" });
    await expect(menu.getByRole("menuitem", { name: "Only IT" })).toBeVisible();
    await menu.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    const rows = page.getByRole("dialog", { name: "The rows behind IT, returned" });
    await expect(rows.getByText(new RegExp(`^${expected} rows, `))).toBeVisible();
    await rows.getByRole("button", { name: "Close" }).last().click();

    await page.getByRole("tab", { name: "Table" }).click();
    await page.getByRole("gridcell", { name: "returned", exact: true }).first().click();
    await expect(page.getByRole("menu", { name: /^Drill down/ })).toHaveCount(0);
    await page.keyboard.press("Enter");
    await page.getByRole("dialog", { name: "status" }).getByRole("button", { name: "Drill down" }).click();
    await page.getByRole("menuitem", { name: "Only returned" }).click();
    await expect(page).toHaveURL(/\/questions\/build\?/);
    // The new question has the pivot table too, with a single column.
    await expect(page.getByRole("columnheader", { name: "returned", exact: true })).toBeVisible();
    await expect(page.getByRole("columnheader", { name: "delivered", exact: true })).toHaveCount(0);
  });

  test("a phone has the menu at the lower edge", async ({ page, library }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    const canvas = card(page, "Orders by month").getByRole("img");
    await expect(canvas).toBeVisible();
    await pressMiddle(canvas);
    const menu = page.getByRole("menu", { name: /^Drill down into / });
    await expect(menu.getByRole("menuitem", { name: "Split by status" })).toBeVisible();
    await expect(async () => {
      // It moves there.
      const box = await menu.boundingBox();
      expect(box?.width).toBe(390);
      expect(Math.round((box?.y ?? 0) + (box?.height ?? 0))).toBe(844);
    }).toPass();
    await screenshot(page, "click-phone");
    await menu.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    await expect(
      page
        .getByRole("dialog", { name: /^The rows behind / })
        .getByRole("gridcell")
        .first(),
    ).toBeVisible();
    await screenshot(page, "click-phone-rows");
  });
});

test.describe("with a finger", () => {
  test.use({ role: "editor", viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });

  test("a tap opens the menu of a bar, a slice and a line, and a scroll or a pinch does not", async ({
    page,
    library,
  }) => {
    const connection = await library.connection({ default_access: "explore" });
    const bars = await library.built(connection, monthly, {
      name: "Bars",
      ...chart("bar", "ordered_at_month", "count"),
    });
    const slices = await library.built(connection, byCountry, {
      name: "Slices",
      parameters: [countries],
      ...chart("pie", "country", "count"),
    });
    const lines = await library.built(connection, monthly, {
      name: "Lines",
      ...chart("line", "ordered_at_month", "count"),
    });
    const dashboard = await library.dashboard(
      [
        { question: bars, width: 12, height: 6 },
        { question: slices, y: 6, width: 12, height: 6 },
        { question: lines, y: 12, width: 12, height: 6 },
      ],
      { name: unique("Shop") },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    const menu = page.getByRole("menu", { name: /^Drill down/ });
    /** A place of a chart in the window, in parts of its width and height. */
    const placeOn = async (name: string, across: number, down: number) => {
      const drawing = card(page, name).getByRole("img");
      await expect(drawing).toBeVisible();
      await drawing.evaluate((element) => {
        element.scrollIntoView({ block: "center" });
      });
      const box = await drawing.boundingBox();
      return {
        x: Math.round((box?.x ?? 0) + (box?.width ?? 0) * across),
        y: Math.round((box?.y ?? 0) + (box?.height ?? 0) * down),
      };
    };

    for (const [name, across, down] of [
      ["Bars", 0.6, 0.7],
      ["Slices", 0.5, 0.5],
      ["Lines", 0.5, 0.5],
    ] as const) {
      const { x, y } = await placeOn(name, across, down);
      if (name === "Slices") {
        // Somewhere on the way out from the middle of the ring.
        let right = 5;
        await expect(async () => {
          right += 15;
          await page.touchscreen.tap(x + right, y);
          await expect(menu).toBeVisible({ timeout: 1000 });
        }).toPass({ intervals: [0] });
      } else {
        // The chart is on the page a moment before it is drawn, and on a busy computer a tap can be too slow to be one.
        await expect(async () => {
          await page.touchscreen.tap(x, y);
          await expect(menu).toBeVisible({ timeout: 2000 });
        }).toPass();
      }
      // These come from the server, after everything that the browser sends for a tap.
      await expect(menu.getByRole("menuitem", { name: /^Split by/ }).first()).toBeVisible();
      await expect(menu).toBeVisible();
      await page.touchscreen.tap(100, 16); // The name of the dashboard, which stays above the cards.
      await expect(menu).toBeHidden();
    }

    // Beside the ring there is nothing to open, so a tap is what it is anywhere else: it takes the focus from a field.
    await page.evaluate(() => {
      document.body.append(Object.assign(document.createElement("input"), { ariaLabel: "Field" }));
    });
    const beside = await placeOn("Slices", 0.02, 0.02);
    const field = page.getByRole("textbox", { name: "Field" });
    await field.evaluate((element) => {
      element.focus({ preventScroll: true });
    });
    await page.touchscreen.tap(beside.x, beside.y);
    await expect(field).not.toBeFocused();
    await expect(menu).toHaveCount(0);
    // A part that opens something takes it too, or the keyboard of the phone would cover the menu.
    const part = await placeOn("Bars", 0.6, 0.7);
    await expect(async () => {
      await field.evaluate((element) => {
        element.focus({ preventScroll: true });
      });
      await page.touchscreen.tap(part.x, part.y);
      await expect(menu).toBeVisible({ timeout: 2000 });
    }).toPass();
    await expect(field).not.toBeFocused();
    await page.touchscreen.tap(100, 16);
    await expect(menu).toBeHidden();

    const { x, y } = await placeOn("Bars", 0.6, 0.7);
    const scrolled = () => page.evaluate(() => window.scrollY);
    const before = await scrolled();
    // Slowly, and so fast that it is over before a tap would be.
    for (const steps of [20, 4]) {
      await moveFingers(page, steps, (part) => [{ x, y: y - 200 * part }]);
      await expect.poll(scrolled).toBeGreaterThan(before + 100);
      await expect(menu).toHaveCount(0);
      await expect(async () => {
        // After a fast one, the page rolls on for a while.
        const top = await scrolled();
        await page.evaluate(
          () =>
            new Promise((resolve) => {
              requestAnimationFrame(() => {
                requestAnimationFrame(resolve);
              });
            }),
        );
        expect(await scrolled()).toBe(top);
      }).toPass();
      await page.evaluate((top) => {
        window.scrollTo(0, top);
      }, before);
      await expect.poll(scrolled).toBe(before);
    }
    await moveFingers(page, 20, (part) => [
      { x: x - 20 - 60 * part, y },
      { x: x + 20 + 60 * part, y },
    ]);
    await expect.poll(() => page.evaluate(() => window.visualViewport?.scale)).toBeGreaterThan(1.5);
    await expect(menu).toHaveCount(0);
  });
});
