import type { Page } from "@playwright/test";

import { expect, screenshot, signIn, test } from "../fixtures.ts";
import { chart, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });

async function boxOf(page: Page, name: string) {
  const box = await card(page, name).boundingBox();
  if (box === null) {
    throw new Error(`${name} is not visible`);
  }
  return box;
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("cards are arranged with the mouse and with the keyboard", async ({ page, library }) => {
    const question = await library.question(await library.connection(), "select 7 as seven");
    const dashboard = await library.dashboard([
      { question, title: "First" },
      { question, title: "Second", x: 6 },
    ]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "Add text" }).click();
    await page.getByLabel("Title").fill("Note");
    await page.getByLabel("Text", { exact: true }).fill("Only paid orders.\n<b>Not bold</b>");
    await page.getByRole("dialog").getByRole("button", { name: "Add text" }).click();
    await expect(card(page, "Note")).toBeVisible();

    // The new card has the focus. It goes above the first one, and announces where it is.
    await expect(page.getByRole("button", { name: "Move Note" })).toBeFocused();
    await page.keyboard.press("ArrowUp");
    await expect(page.getByText("Note is at column 1, row 1.")).toBeAttached();
    await expect.poll(async () => (await boxOf(page, "First")).y - (await boxOf(page, "Note")).y).toBeGreaterThan(50);

    const before = await boxOf(page, "Note");
    await page.getByRole("group", { name: "Note" }).getByRole("slider").focus();
    await page.keyboard.press("ArrowRight");
    await expect.poll(async () => (await boxOf(page, "Note")).width).toBeGreaterThan(before.width + 20);

    // By the title, to the place of the other card.
    // Hovering waits until nothing moves any more.
    await card(page, "Second").getByText("Second", { exact: true }).hover();
    const first = await boxOf(page, "First");
    await page.mouse.down();
    await page.mouse.move(first.x + 80, first.y + 25, { steps: 12 });
    await page.mouse.move(first.x + 60, first.y + 15, { steps: 4 });
    await page.mouse.up();
    await expect.poll(async () => (await boxOf(page, "Second")).x).toBeLessThan(first.x + 10);
    await screenshot(page, "dashboard-edit");

    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
    const places = async () =>
      Object.fromEntries(
        await Promise.all(
          ["First", "Second", "Note"].map(async (name) => {
            const { x, y } = await boxOf(page, name);
            return [name, [Math.round(x), Math.round(y)]] as const;
          }),
        ),
      );
    await expect(card(page, "Second").getByText("7", { exact: true })).toBeVisible();
    await expect(page.getByRole("slider")).toHaveCount(0);
    const saved = await places();
    await page.reload();
    await expect(card(page, "Second").getByText("7", { exact: true })).toBeVisible();
    await expect(page.getByText("<b>Not bold</b>")).toBeVisible();
    expect(await places()).toEqual(saved);
  });

  test("unsaved changes are not lost by accident", async ({ page, library }) => {
    const dashboard = await library.dashboard([{ body: "A text", title: "Note" }]);
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await page.getByRole("button", { name: "More for Note" }).click();
    await page.getByRole("menuitem", { name: "Remove" }).click();
    await page.getByRole("link", { name: "Questions" }).click();
    const dialog = page.getByRole("alertdialog", { name: "Leave without saving?" });
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(page.getByText("No cards yet")).toBeVisible();
    await page.getByRole("main").getByRole("button", { name: "Cancel" }).first().click();
    await dialog.getByRole("button", { name: "Discard changes" }).click();
    await expect(card(page, "Note")).toBeVisible();
  });

  test("a phone shows all of the grid while it is edited", async ({ page, library }) => {
    const question = await library.question(
      await library.connection(),
      "select 7 as orders_that_were_returned_within_thirty_days",
    );
    const dashboard = await library.dashboard([
      { question, title: "Left" },
      { question, title: "Right", x: 6 },
    ]);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/dashboards/${dashboard.id}`);
    // A name that is cut can be read without a mouse.
    const name = card(page, "Left").getByRole("button", { name: /^orders_that/ });
    await name.focus();
    const before = await name.boundingBox();
    await page.keyboard.press("Enter");
    await expect.poll(async () => (await name.boundingBox())?.height).toBeGreaterThan((before?.height ?? 0) * 1.5);
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await expect(card(page, "Right")).toBeVisible();
    const right = await boxOf(page, "Right");
    expect(right.x + right.width).toBeLessThanOrEqual(390);
    // Nothing around the cards can be moved to the side either.
    const scrolls = await card(page, "Right").evaluate((element) => {
      const around: Element[] = [];
      for (let next = element.parentElement; next !== null; next = next.parentElement) {
        around.push(next);
      }
      return around.filter(({ scrollWidth, clientWidth }) => scrollWidth > clientWidth).length;
    });
    expect(scrolls).toBe(0);
    await screenshot(page, "dashboard-edit-phone");
  });
});

test("signing in again while editing keeps the changes, even if someone else saved", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 4(01|09)/);
  const person = await library.user("editor");
  await signIn(page.context().request, person);
  const dashboard = await library.dashboard([{ body: "A text", title: "Note" }]);
  await page.goto(`/dashboards/${dashboard.id}/edit`);
  await page.getByRole("button", { name: "More for Note" }).click();
  await page.getByRole("menuitem", { name: "Edit text" }).click();
  await page.getByLabel("Text", { exact: true }).fill("My text");
  await page.getByRole("button", { name: "Apply" }).click();

  await library.send("PUT", `/api/dashboards/${dashboard.id}`, {
    name: "Theirs",
    description: "",
    version: 1,
    cards: [],
  });
  await page.context().clearCookies();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByLabel("Password", { exact: true }).fill(person.password);
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog")).toBeHidden();
  await expect(page.getByText("My text")).toBeVisible();
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("button", { name: "Replace theirs with mine" }).click();
  await expect(page.getByRole("heading", { name: dashboard.name })).toBeVisible();
  await expect(page.getByText("My text")).toBeVisible();
});

test("changes of a dashboard that someone deleted become a new one", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 404/);
  await signIn(page.context().request, await library.user("editor"));
  const question = await library.question(await library.connection(), "select 7 as seven");
  const dashboard = await library.dashboard([
    { question, title: "Seven" },
    { body: "A text", title: "Note", y: 4 },
  ]);
  await page.goto(`/dashboards/${dashboard.id}/edit`);
  await page.getByRole("button", { name: "More for Note" }).click();
  await page.getByRole("menuitem", { name: "Edit text" }).click();
  await page.getByLabel("Text", { exact: true }).fill("My text");
  await page.getByRole("button", { name: "Apply" }).click();
  await library.send("DELETE", `/api/dashboards/${dashboard.id}`);
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const offer = page.getByRole("region", { name: `Your unsaved changes of ${dashboard.name}` });
  await expect(offer).toContainText("My text");
  await screenshot(page, "dashboard-deleted");
  await offer.getByRole("button", { name: "Save as a new dashboard" }).click();
  await expect(card(page, "Seven").getByText("7", { exact: true })).toBeVisible();
  await expect(card(page, "Note")).toContainText("My text");
  expect(page.url()).not.toContain(dashboard.id);
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a card that cannot be shown does not break the others", async ({ page, library }) => {
    const open = await library.connection();
    const closed = await library.connection({ default_access: "none" });
    const works = await library.question(open, "select category, count(*) as products from products group by 1", {
      name: unique("Products"),
      ...chart("bar", "category", "products"),
    });
    const fails = await library.question(open, "select secret_column from orders", { name: unique("Broken") });
    const hidden = await library.question(closed, "select 1", { name: unique("Hidden") });
    const gone = await library.question(open, "select 1");
    const dashboard = await library.dashboard([
      { question: fails },
      { question: hidden, x: 6 },
      { question: gone, y: 4 },
      { question: works, x: 6, y: 4 },
    ]);
    await library.deleteForGood("question", gone);

    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, works.name).getByRole("list", { name: /^Bar chart of products/ })).toBeVisible();
    await expect(card(page, fails.name)).toContainText("The query failed");
    // Neither the SQL nor what it is about.
    await expect(card(page, fails.name)).not.toContainText("secret_column");
    await expect(card(page, "No access")).toContainText("You do not have access");
    await expect(page.getByText(hidden.name)).toBeHidden();
    await expect(card(page, "Question deleted")).toContainText("was deleted");
    await screenshot(page, "dashboard-failing-cards");
  });

  test("rows come with the name of the question that ran", async ({ page, library }) => {
    const [before, after] = [await library.connection(), await library.connection()];
    const question = await library.question(before, "select 1 as january", { name: unique("January") });
    const dashboard = await library.dashboard([{ question }]);
    const february = unique("February");
    // The question changes after the page was loaded.
    const change = (version: number, name: string, sql: string) =>
      library.send("PUT", `/api/questions/${question.id}`, {
        connection_id: after.id,
        name,
        description: "",
        kind: "sql",
        sql,
        parameters: [],
        visualization: { type: "table" },
        version,
      });
    // Every run waits for it: in development React starts the cards twice, and stops the first run.
    let changed: Promise<unknown> | undefined;
    await page.route(`**/api/dashboards/${dashboard.id}/cards/*/run`, async (route) => {
      await (changed ??= change(1, february, "select 2 as february"));
      await route.continue();
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, february).getByText("2", { exact: true })).toBeVisible();

    await page.goto(`/questions/${question.id}`);
    await expect(page.getByRole("gridcell", { name: "2" })).toBeVisible();
    const march = unique("March");
    await change(2, march, "select 3 as march");
    await page.getByRole("button", { name: "Run" }).click();
    await expect(page.getByRole("heading", { name: march })).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "3" })).toBeVisible();
    await expect(page.getByText("Rows of an earlier query")).toBeHidden();
  });

  test("a dashboard refreshes on request and by itself", async ({ page, library }) => {
    const question = await library.question(await library.connection(), "select clock_timestamp()::text as now");
    const dashboard = await library.dashboard([{ question }], { refresh_seconds: 10 });
    await page.clock.install();
    await page.goto(`/dashboards/${dashboard.id}`);
    const value = card(page, question.name).getByRole("gridcell").first();
    let last = await value.textContent();
    const changes = async () => {
      await expect(value).not.toHaveText(last ?? "");
      last = await value.textContent();
    };
    await page.getByRole("button", { name: "Refresh" }).click();
    await changes();
    await page.clock.runFor(11_000);
    await changes();
    await page.clock.runFor(11_000);
    await changes();
  });

  test("cards say that they wait for each other, and can be cancelled", async ({ page, library }) => {
    const connection = await library.connection({ max_connections: 1 });
    // Which of the two gets the only place is open.
    const slow = [
      await library.question(connection, "select 1, pg_sleep(50)"),
      await library.question(connection, "select 2, pg_sleep(50)"),
    ];
    const dashboard = await library.dashboard(slow.map((question, index) => ({ question, x: index * 6 })));
    await page.goto(`/dashboards/${dashboard.id}`);
    const cards = page.getByRole("region");
    await expect(cards.filter({ hasText: "Waiting for your other queries" })).toHaveCount(1);
    await expect(cards.filter({ hasText: "Running the query" })).toHaveCount(1);
    await screenshot(page, "dashboard-waiting");
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(cards.filter({ hasText: "The query was stopped" })).toHaveCount(2);
    await expect(page.getByRole("button", { name: "Refresh" })).toBeFocused();
    await expect(page.getByRole("button", { name: "Cancel" })).toBeHidden();
  });

  test("cards on the screen run before the rest, also after scrolling", async ({ page, library }) => {
    const question = await library.question(await library.connection(), "select 7 as seven");
    const names = Array.from({ length: 12 }, (_, index) => `Part ${String(index + 1)}`);
    const dashboard = await library.dashboard(
      names.map((title, index) => ({ question, title, y: index * 8, width: 12, height: 8 })),
    );
    const asked: string[] = [];
    const held: (() => void)[] = [];
    let isHeld = true;
    await page.route(`**/api/dashboards/${dashboard.id}/cards/*/run`, async (route) => {
      const place = dashboard.cards.findIndex(({ id }) => route.request().url().includes(id));
      asked.push(names[place] ?? "");
      if (isHeld) {
        await new Promise<void>((resolve) => {
          held.push(resolve);
        });
      }
      await route.continue();
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect.poll(() => new Set(asked)).toEqual(new Set(["Part 1", "Part 2", "Part 3"]));
    await page.getByRole("region", { name: "Part 12", exact: true }).scrollIntoViewIfNeeded();
    await expect(page.getByRole("region", { name: "Part 12", exact: true })).toBeInViewport({ ratio: 0.9 });
    const before = asked.length;
    isHeld = false;
    for (const release of held) {
      release();
    }
    for (const name of names) {
      await expect(page.getByRole("region", { name, exact: true }).getByText("7", { exact: true })).toHaveCount(1);
    }
    expect(asked.slice(before)).toEqual([
      "Part 11",
      "Part 12",
      "Part 10",
      "Part 9",
      "Part 8",
      "Part 7",
      "Part 6",
      "Part 5",
      "Part 4",
    ]);
  });

  test("a pie names its slices once, and nothing looks selected before it is used", async ({ page, library }) => {
    const connection = await library.connection();
    const pie = await library.question(connection, "select category, count(*) as products from products group by 1", {
      name: unique("Categories"),
      ...chart("pie", "category", "products"),
    });
    const table = await library.question(connection, "select id, name from products order by id", {
      name: unique("Products"),
    });
    const dashboard = await library.dashboard([
      { question: pie, height: 5 },
      { question: table, x: 6, height: 5 },
      { question: pie, title: "Small", y: 5, width: 2, height: 5 },
    ]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, pie.name).getByRole("img", { name: /^Pie chart/ })).toBeVisible();
    // Also where there is little room, and none of them is cut.
    for (const name of [pie.name, "Small"]) {
      const names = card(page, name).getByRole("list", { name: "Series" }).getByRole("button");
      await expect(names).toHaveCount(7);
      expect(
        await names.evaluateAll(
          (all) =>
            all
              .flatMap((name) => [...name.querySelectorAll("span")])
              .filter((text) => text.scrollWidth > text.clientWidth + 1).length,
        ),
      ).toBe(0);
    }
    await expect(card(page, table.name).getByRole("gridcell").first()).toBeVisible();
    await expect(page.getByRole("gridcell", { selected: true })).toHaveCount(0);
    await screenshot(page, "dashboard-pie");
    await card(page, table.name).getByRole("gridcell").first().click();
    await expect(page.getByRole("gridcell", { selected: true })).toHaveCount(1);
  });

  test("a phone shows the cards one below the other", async ({ page, library }) => {
    const question = await library.question(await library.connection(), "select id, name from products order by id");
    const dashboard = await library.dashboard([
      { question, title: "Right", x: 6 },
      { question, title: "Left" },
    ]);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, "Right").getByRole("gridcell").first()).toBeVisible();
    const [left, right] = [await boxOf(page, "Left"), await boxOf(page, "Right")];
    expect(right.y).toBeGreaterThan(left.y + left.height);
    expect(left.width).toBeGreaterThan(340);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await screenshot(page, "dashboard-phone");
  });
});
