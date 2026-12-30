import type { Page } from "@playwright/test";

import { url } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

/** A dashboard with a line for each day around a change of the clocks in Rome, and bars by month. */
async function sales(library: Library) {
  const connection = await library.connection({ time_zone: "Europe/Rome", default_access: "sql" });
  const folder = await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Shop") });
  const days = await library.question(
    connection,
    "select date_trunc('day', ordered_at at time zone 'UTC') as day, count(*) as orders from orders where ordered_at >= '2026-03-20' and ordered_at < '2026-04-05' group by 1 order by 1",
    { ...chart("line", "day", "orders"), folder_id: folder.id },
  );
  const months = await library.question(
    connection,
    "select month, sum(revenue) as revenue from monthly_sales where month >= '2025-07-01' group by month order by month",
    { ...chart("bar", "month", "revenue"), folder_id: folder.id },
  );
  const countries = await library.question(
    connection,
    "select country, count(*) as customers from customers group by 1 order by 2 desc limit 6",
    { ...chart("bar", "country", "customers"), folder_id: folder.id },
  );
  const releases = await library.question(
    connection,
    "select timestamptz '2026-03-23 08:00+01' as released_at, 'Version ' || n as name from generate_series(3, 3) n",
    { name: unique("Releases"), folder_id: folder.id },
  );
  const dashboard = await library.dashboard(
    [
      { question: days, title: "Orders", width: 12, height: 5 },
      { question: months, title: "Revenue", y: 5, height: 5 },
      { question: countries, title: "Customers", x: 6, y: 5, height: 5 },
    ],
    { name: unique("Sales"), folder_id: folder.id },
  );
  return { connection, folder, releases, dashboard };
}

const card = (page: Pick<Page, "getByRole">, name: string) => page.getByRole("region", { name, exact: true });
const marks = (page: Pick<Page, "getByRole">, name: string) =>
  card(page, name).getByRole("toolbar", { name: "Events" }).getByRole("button");

async function write(
  page: Page,
  folder: { id: string },
  name: string,
  day: string,
  more: { time?: string; description?: string } = {},
) {
  await page.getByRole("button", { name: "New event" }).click();
  const form = page.getByRole("dialog", { name: "New event" });
  await form.getByLabel("Name").fill(name);
  await form.getByLabel("Day").fill(day);
  await form.getByLabel("Time (optional)").fill(more.time ?? "");
  await form.getByLabel("Description").fill(more.description ?? "");
  await form.getByLabel("Folder").selectOption(folder.id);
  await form.getByRole("button", { name: "Save" }).click();
  await expect(form).toBeHidden();
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("events are written once, and are on every chart over time", async ({ page, library }) => {
    const { folder, releases, dashboard } = await sales(library);
    const [launch, price] = [unique("New shop"), unique("New prices")];
    await page.goto("/events");
    await write(page, folder, launch, "2026-03-29", { description: "With a new checkout" });
    // Half past eleven in the evening here is the next day in Rome.
    await write(page, folder, price, "2026-04-01", { time: "23:30" });
    await page.getByRole("button", { name: "From a question" }).click();
    await page
      .getByRole("combobox", { name: "Search questions" })
      .or(page.getByRole("searchbox", { name: "Search questions" }))
      .fill(releases.name);
    await page.getByRole("option", { name: releases.name }).click();
    const form = page.getByRole("dialog", { name: `Events from ${releases.name}` });
    await expect(form.getByLabel("When")).toHaveValue("released_at");
    await expect(form.getByLabel("Folder")).toHaveValue(folder.id);
    await form.getByRole("button", { name: "Save" }).click();
    await expect(
      page.getByRole("table", { name: "Questions with events" }).getByRole("row", { name: releases.name }),
    ).toBeVisible();

    const runs: string[] = [];
    page.on("request", (request) => {
      if (request.url().includes("/event-questions/")) {
        runs.push(request.url());
      }
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    const names = marks(page, "Orders");
    await expect(names).toHaveCount(3);
    await expect(names.nth(0)).toHaveAccessibleName(/^Mar 23, 2026, 08:00.*: Version 3$/);
    await expect(names.nth(1)).toHaveAccessibleName(`Mar 29, 2026: ${launch}, With a new checkout`);
    await expect(names.nth(2)).toHaveAccessibleName(new RegExp(`^Apr 2, 2026, 01:30.*: ${price}$`));
    // In a chart by month, two of them were in March.
    await expect(marks(page, "Revenue")).toHaveCount(2);
    await expect(marks(page, "Revenue").nth(0)).toHaveText("2");
    await expect(card(page, "Customers").getByRole("toolbar")).toHaveCount(0);
    expect(runs).toHaveLength(1);

    // The line lies on the middle of a bar, which still answers.
    const mark = await marks(page, "Revenue").nth(0).boundingBox();
    const [x, y] = [(mark?.x ?? 0) + 12, (mark?.y ?? 0) + 120];
    expect(await page.evaluate(([left, top]) => document.elementFromPoint(left, top)?.tagName, [x, y] as const)).toBe(
      "CANVAS",
    );
    await page.mouse.move(x, y);
    await expect(card(page, "Revenue").getByText(/^Mar (1, )?2026/)).toBeVisible();
    await page.mouse.move(5, 5);

    // Each day has the same width, also the one with 23 hours, so the mark is at its place.
    const [first, second, third] = (await Promise.all(
      [0, 1, 2].map(async (index) => (await names.nth(index).boundingBox())?.x ?? 0),
    )) as [number, number, number];
    expect((second - first) / (third - first)).toBeCloseTo(6 / 10, 2);

    await names.nth(0).focus();
    await page.keyboard.press("ArrowRight");
    await expect(names.nth(1)).toBeFocused();
    await expect(
      card(page, "Orders").getByRole("tooltip", { includeHidden: true }).filter({ hasText: launch, visible: true }),
    ).toContainText("With a new checkout");
    await screenshot(page, "events-dashboard");
    await page.keyboard.press("Escape");
    await expect(
      card(page, "Orders").getByRole("tooltip", { includeHidden: true }).filter({ hasText: launch, visible: true }),
    ).toHaveCount(0);

    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "Name and refresh" }).click();
    await page.getByRole("dialog", { name: "Name and refresh" }).getByLabel("Event markers").uncheck();
    await page.getByRole("button", { name: "Apply" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Share" })).toBeVisible();
    await expect(card(page, "Orders").getByRole("img", { name: /^Line chart/ })).toBeVisible();
    await expect(page.getByRole("toolbar", { name: "Events" })).toHaveCount(0);
  });
});

/** Orders by month, whose bars and points can be pressed, and an event in one of the months. */
async function pressable(library: Library, type: "bar" | "line" = "bar") {
  const connection = await library.connection({ default_access: "explore" });
  const folder = await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Shop") });
  const months = await library.built(
    connection,
    {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ alias: "orders", column: "ordered_at", time_bucket: "month" }, { aggregate: "count" }],
      sorts: [{ column: 0 }],
    },
    { ...chart(type, "ordered_at_month", "count"), folder_id: folder.id },
  );
  const dashboard = await library.dashboard([{ question: months, title: "Orders", width: 12, height: 6 }], {
    name: unique("Sales"),
    folder_id: folder.id,
  });
  await library.send("POST", "/api/events", { name: "New shop", day: "2025-06-12", folder_id: folder.id });
  return dashboard;
}

test.describe("with parts that can be pressed", () => {
  test.use({ role: "editor" });

  test("a press on a bar below a line belongs to the bar, and one on the mark to the event", async ({
    page,
    library,
  }) => {
    const dashboard = await pressable(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    const mark = marks(page, "Orders").first();
    await expect(mark).toHaveAccessibleName("Jun 12, 2025: New shop");
    const menu = page.getByRole("menu", { name: /^Drill down into / });
    await mark.click();
    await expect(
      card(page, "Orders").getByRole("tooltip", { includeHidden: true }).filter({ hasText: "New shop", visible: true }),
    ).toBeVisible();
    await expect(menu).toHaveCount(0);

    const box = await mark.boundingBox();
    const canvas = await card(page, "Orders").getByRole("img").boundingBox();
    // On the line itself, near the foot of the bar.
    await page.mouse.click((box?.x ?? 0) + 12, (canvas?.y ?? 0) + (canvas?.height ?? 0) - 45);
    await expect(page.getByRole("menu", { name: /^Drill down into Jun (1, )?2025/ })).toBeVisible();
    await screenshot(page, "events-and-clicks", { fullPage: false });
    await page.keyboard.press("Escape");
  });

  test("a question that comes from a card keeps the events of the dashboard, and one Escape closes the comparison", async ({
    page,
    library,
  }) => {
    const connection = await library.connection({ default_access: "explore" });
    const [shop, answers] = [
      await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Shop") }),
      await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Answers") }),
    ];
    const event = unique("New prices");
    await library.send("POST", "/api/events", { name: event, description: "", day: "2026-04-14", folder_id: shop.id });
    const question = await library.built(
      connection,
      {
        source: { alias: "orders", schema: "public", table: "orders" },
        columns: [{ alias: "orders", column: "ordered_at", time_bucket: "month" }, { aggregate: "count" }],
        sorts: [{ column: 0 }],
      },
      { ...chart("line", "ordered_at_month", "count"), folder_id: answers.id },
    );
    const dashboard = await library.dashboard([{ question, title: "Orders", width: 12, height: 6 }], {
      name: unique("Sales"),
      folder_id: shop.id,
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(marks(page, "Orders")).toHaveCount(1);
    const dialog = page.getByRole("dialog", { name: "What changed in Jun 2026?" });
    const ask = async () => {
      await card(page, "Orders").getByRole("application").focus();
      await page.keyboard.press("ArrowRight");
      await page.keyboard.press("End");
      await page.keyboard.press("Enter");
      const item = page.getByRole("menuitem", { name: "What changed?" });
      await expect(item).toBeVisible();
      await page.keyboard.press("ArrowDown");
      await expect(item).toBeFocused();
      await page.keyboard.press("Enter");
      await expect(dialog.getByRole("table")).toBeVisible();
    };
    await ask();
    await expect(dialog.getByRole("button", { name: "Close" }).first()).toBeFocused();
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();

    await ask();
    await dialog.getByRole("button", { name: /^Show all periods by/ }).click();
    await expect(page).toHaveURL(/\/questions\/build\?/);
    const kept = page.getByRole("toolbar", { name: "Events" }).getByRole("button");
    await expect(kept).toHaveAccessibleName(`Apr 14, 2026: ${event}`);
    // Also after the page was loaded again.
    await page.reload();
    await expect(kept).toHaveCount(1);
  });

  test("the keyboard goes from the parts of a chart to its events, and each has its own arrows", async ({
    page,
    library,
  }) => {
    const dashboard = await pressable(library, "line");
    await page.goto(`/dashboards/${dashboard.id}`);
    const parts = card(page, "Orders").getByRole("application");
    await expect(parts).toHaveAccessibleName(/The events are the next stop of the Tab key\.$/);
    await parts.focus();
    await page.keyboard.press("ArrowRight");
    await expect(card(page, "Orders").getByRole("status").filter({ hasText: /2024/ })).toHaveCount(1);
    await expect(parts).toBeFocused();
    await page.keyboard.press("Tab");
    await expect(marks(page, "Orders").first()).toBeFocused();
    // Enter on a mark tells what happened, and opens no next steps.
    await page.keyboard.press("Enter");
    await expect(
      card(page, "Orders").getByRole("tooltip", { includeHidden: true }).filter({ hasText: "New shop", visible: true }),
    ).toBeVisible();
    await expect(page.getByRole("menu", { name: /^Drill down into / })).toHaveCount(0);
    await page.keyboard.press("Shift+Tab");
    await expect(parts).toBeFocused();
    await page.keyboard.press("Enter");
    await expect(page.getByRole("menu", { name: /^Drill down into / })).toBeVisible();
  });

  test("the marks can be seen in every theme, in light and dark", async ({ page, library }) => {
    const dashboard = await pressable(library);
    await page.goto("/account");
    const themes = page.getByRole("list", { name: "Themes" }).getByRole("button", { name: /^(?!More about)/ });
    await expect(themes.first()).toBeVisible();
    const names = await themes.evaluateAll((buttons) =>
      buttons.map((button) => button.getAttribute("aria-label") ?? button.textContent.trim()),
    );
    expect(names.length).toBeGreaterThanOrEqual(6);
    for (const name of names) {
      await page.goto("/account");
      await page.getByRole("list", { name: "Themes" }).getByRole("button", { name, exact: true }).click();
      await expect(
        page.getByRole("list", { name: "Themes" }).getByRole("button", { name, exact: true, pressed: true }),
      ).toBeVisible();
      await page.goto(`/dashboards/${dashboard.id}`);
      for (const colorScheme of ["light", "dark"] as const) {
        await page.emulateMedia({ colorScheme });
        const mark = marks(page, "Orders").first();
        await expect(mark).toBeVisible();
        const ratio = await mark.evaluate((button) => {
          const pen = document.createElement("canvas").getContext("2d", { willReadFrequently: true });
          const light = (color: string) => {
            if (pen === null) {
              return 0;
            }
            pen.fillStyle = color;
            pen.fillRect(0, 0, 1, 1);
            const [red = 0, green = 0, blue = 0] = [...pen.getImageData(0, 0, 1, 1).data].map((part) =>
              part / 255 <= 0.04045 ? part / 255 / 12.92 : ((part / 255 + 0.055) / 1.055) ** 2.4,
            );
            return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
          };
          const ground = button.closest("section");
          const [one, other] = [
            light(getComputedStyle(button.firstElementChild ?? button).backgroundColor),
            light(ground === null ? "white" : getComputedStyle(ground).backgroundColor),
          ];
          return (Math.max(one, other) + 0.05) / (Math.min(one, other) + 0.05);
        });
        expect(ratio, `${name}, ${colorScheme}`).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});

test("nobody learns of events that they may not see", async ({ browser, library }) => {
  const { connection, folder, releases, dashboard } = await sales(library);
  const [author, stranger] = [await library.user("editor"), await library.user("viewer")];
  await library.grant(connection, stranger, "none");
  const [open, secret] = [unique("Open"), unique("Secret")];
  await library.send("POST", "/api/event-questions", {
    question_id: releases.id,
    time_column: "released_at",
    name_column: "name",
    folder_id: folder.id,
  });
  const mine = await browser.newContext({ baseURL: url, storageState: signedOut, locale: "en-US", timezoneId: "UTC" });
  await signIn(mine.request, author);
  await mine.request.post("/api/events", { data: { name: open, day: "2026-03-25", folder_id: folder.id } });
  await mine.request.post("/api/events", { data: { name: secret, day: "2026-03-27", folder_id: "personal" } });
  const page = await mine.newPage();
  await page.goto(`/dashboards/${dashboard.id}`);
  await expect(marks(page, "Orders")).toHaveCount(3);
  await mine.close();

  const theirs = await browser.newContext({
    baseURL: url,
    storageState: signedOut,
    locale: "en-US",
    timezoneId: "UTC",
  });
  await signIn(theirs.request, stranger);
  const other = await theirs.newPage();
  await other.goto("/events");
  await expect(other.getByRole("row", { name: open })).toBeVisible();
  await expect(other.getByText(secret)).toHaveCount(0);
  await expect(other.getByText(releases.name)).toHaveCount(0);
  await expect(other.getByRole("button", { name: "New event" })).toHaveCount(0);
  await theirs.close();
});

test.describe("from programs", () => {
  test.use({ role: "editor" });

  test("a program sends an event, corrects it, and stops when its address is revoked", async ({
    page,
    library,
    browser,
  }) => {
    const { folder, dashboard } = await sales(library);
    const program = unique("Deployments");
    await page.goto("/events");
    await page.getByRole("link", { name: "From a program" }).first().click();
    await page.getByRole("button", { name: "New address" }).first().click();
    const form = page.getByRole("dialog", { name: "New address for events" });
    await form.getByLabel("Name").fill(program);
    await form.getByLabel("Folder").selectOption(folder.id);
    await screenshot(page, "event-address-new", { fullPage: false });
    await form.getByRole("button", { name: "Create address" }).click();
    const made = page.getByRole("dialog", { name: `The secret of ${program}` });
    const secret = await made.getByLabel("Secret", { exact: true }).inputValue();
    const whole = await made.getByLabel("Address with the secret in it").inputValue();
    expect(whole).toBe(`${url}/api/incoming-events/${secret}`);

    // Nobody is signed in there.
    const outside = await browser.newContext({ storageState: signedOut });
    const tell = async (address: string, data: object, headers = {}) =>
      (await outside.request.post(address, { data, headers })).status();
    const release = unique("Release 2.4");
    expect(
      await tell(
        `${url}/api/incoming-events`,
        { name: release, id: "2.4", day: "2026-03-25" },
        { Authorization: `Bearer ${secret}` },
      ),
    ).toBe(204);
    await made.getByRole("button", { name: "Done" }).click();
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(marks(page, "Orders")).toHaveAccessibleName(`Mar 25, 2026: ${release}`);
    expect(await tell(whole, { name: `${release}.1`, id: "2.4" })).toBe(204);
    await page.reload();
    await expect(marks(page, "Orders")).toHaveAccessibleName(`Mar 25, 2026: ${release}.1`);
    await page.goto("/events");
    await expect(page.getByRole("row", { name: `${release}.1` })).toContainText(program);

    await page.goto("/events/addresses");
    const row = page.getByRole("row", { name: program });
    await expect(row).not.toContainText("Never");
    await screenshot(page, "event-addresses", { fullPage: false });
    await page.getByRole("button", { name: `More for ${program}` }).click();
    await page.getByRole("menuitem", { name: "Revoke" }).click();
    await page.getByRole("alertdialog").getByRole("button", { name: "Revoke" }).click();
    await expect(row).toBeHidden();
    expect(await tell(whole, { name: "Late" })).toBe(401);
    await outside.close();
    await page.goto("/events");
    await expect(page.getByRole("row", { name: `${release}.1` })).toContainText(program);
  });
});
