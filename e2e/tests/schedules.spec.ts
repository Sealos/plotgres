import type { Page } from "@playwright/test";

import { accounts, metadata } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { chart, unique } from "../library.ts";
import { connect } from "../sample.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const strip = (page: Page) => page.getByRole("group", { name: "Schedule" });
const daily = { frequency: "daily", time: "07:00", time_zone: "Europe/Rome" };

/** Lets the next time of the schedule of a question come. An instance looks once a minute. */
async function passTime(question: { id: string }) {
  await using database = await connect(metadata.login, metadata.database);
  await database.client.query(
    "UPDATE plotgres.question_results SET started_at = started_at - interval '1 day' WHERE question_id = $1",
    [question.id],
  );
  await database.client.query(
    `UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'
      WHERE id = (SELECT schedule_id FROM plotgres.question_schedules WHERE question_id = $1)`,
    [question.id],
  );
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a question is scheduled in plain words, and everyone sees the stored result", async ({
    page,
    library,
    browser,
  }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(
      connection,
      "select status, count(*) as orders from orders group by status order by 2 desc",
      {
        name: unique("Orders by status"),
        ...chart("bar", "status", "orders"),
      },
    );
    await page.goto(`/questions/${question.id}`);
    await expect(page.getByRole("status").filter({ hasText: /rows in/ })).toBeVisible();
    await page.getByRole("button", { name: "More for this question" }).click();
    await page.getByRole("menuitem", { name: "Schedule" }).click();
    const dialog = page.getByRole("dialog", { name: "Schedule" });
    await dialog.getByLabel("Run it").selectOption("On chosen days");
    await dialog.getByRole("button", { name: /^Time zone:/ }).click();
    await page.getByRole("combobox", { name: "Search time zones" }).fill("rome");
    await screenshot(page, "time-zone-search");
    await page.keyboard.press("Enter");
    await expect(dialog.getByText("Every weekday at 07:00, Europe/Rome")).toBeVisible();
    await screenshot(page, "schedule-dialog");
    await dialog.getByRole("button", { name: "Save schedule" }).click();

    await expect(strip(page)).toContainText("Every weekday at 07:00, Europe/Rome");
    await expect(strip(page)).toContainText("Next run:");
    // The first result is stored at once. A reload can be too early for it, and then shows the rows of a new run.
    await expect(async () => {
      await page.reload();
      await expect(strip(page)).toContainText(/From \d\d:\d\d today/, { timeout: 5000 });
    }).toPass();
    await expect(page.getByRole("list", { name: /^Bar chart.* with 6 points/ })).toBeVisible();
    await screenshot(page, "scheduled-question");

    const viewer = await browser.newContext({ storageState: signedOut });
    await signIn(viewer.request, accounts.viewer);
    const other = await viewer.newPage();
    await other.goto(`/questions/${question.id}`);
    await expect(strip(other)).toContainText(/From \d\d:\d\d today/);
    await expect(strip(other).getByRole("button")).toHaveCount(0);
    await other.setViewportSize({ width: 390, height: 844 });
    await expect(other.getByRole("list", { name: /^Bar chart.* with 6 points/ })).toBeVisible();
    await screenshot(other, "scheduled-question-viewer-phone");
    const download = other.waitForEvent("download");
    await other.getByRole("button", { name: "Export as CSV" }).click();
    expect((await download).suggestedFilename()).toBe(`${question.name}.csv`);

    // Running it now is for everyone.
    await other.getByRole("button", { name: "Run now" }).click();
    await expect(strip(other)).not.toContainText("From");
    await viewer.close();

    await page.getByRole("button", { name: "Change schedule" }).click();
    await dialog.getByRole("button", { name: "Remove schedule" }).click();
    await expect(strip(page)).toBeHidden();
  });

  test("a dashboard says which cards are stored, and runs only the others again", async ({ page, library }) => {
    const connection = await library.connection();
    const stored = await library.question(
      connection,
      "select to_char(date_trunc('month', ordered_at), 'YYYY-MM') as month, count(*) as orders from orders group by 1 order by 1",
      {
        name: unique("Orders"),
        ...chart("line", "month", "orders"),
      },
    );
    const live = await library.question(connection, "select name, price from products order by price desc limit 5");
    await library.send("PUT", `/api/questions/${stored.id}/schedule`, daily);
    const dashboard = await library.dashboard(
      [
        { question: stored, title: "Orders by month" },
        { question: live, title: "Most expensive products", x: 6 },
      ],
      { name: unique("Sales") },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, "Most expensive products").getByRole("grid")).toBeVisible();
    await expect(card(page, "Orders by month").getByRole("img")).toBeVisible();
    const bodies: unknown[] = [];
    page.on("request", (request) => {
      if (request.url().endsWith("/run")) {
        bodies.push(request.postDataJSON());
      }
    });
    await page.getByRole("button", { name: "Refresh" }).click();
    await expect(card(page, "Orders by month")).toContainText(/From \d\d:\d\d today/);
    await expect(card(page, "Most expensive products")).toContainText("Live");
    expect(bodies).toEqual([
      { version: 1, filters: {}, stored: true },
      { version: 1, filters: {} },
    ]);
    await screenshot(page, "dashboard-stored-and-live");
    // However little room there is, the titles give way and not what is said about the results.
    for (const width of [800, 390]) {
      await page.setViewportSize({ width, height: 800 });
      for (const text of [/^From \d\d:\d\d today$/, /^Live$/]) {
        const age = page.getByText(text);
        await age.scrollIntoViewIfNeeded();
        await expect(age).toBeInViewport({ ratio: 1 });
      }
    }
    await page.setViewportSize({ width: 1280, height: 720 });

    await card(page, "Orders by month").getByRole("button", { name: "Run Orders by month now" }).click();
    await expect(card(page, "Orders by month")).not.toContainText("From");
    expect(bodies.at(-1)).toEqual({ version: 1, filters: {}, stored: false });
  });
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("a failed run keeps the earlier result, and administrators see it", async ({ page, library }) => {
    // An instance looks for schedules only once a minute.
    test.setTimeout(150_000);
    const connection = await library.connection();
    const question = await library.question(
      connection,
      "select sum(quantity * unit_price) as revenue from order_lines",
      { name: unique("Revenue") },
    );
    const path = `/api/questions/${question.id}`;
    await library.send("PUT", `${path}/schedule`, daily);
    await page.request.post(`${path}/run`, { data: {} });
    await passTime(question);
    await expect
      .poll(
        async () => {
          const answer = await library.send<{ last_run: { status: string } | null }>("GET", `${path}/schedule`);
          return answer.last_run?.status;
        },
        { timeout: 90_000, intervals: [1000] },
      )
      .toBe("succeeded");
    await page.goto("/activity/schedules");
    const row = page.getByRole("table", { name: "Schedules" }).getByRole("row", { name: question.name });
    await expect(row).toContainText("Succeeded");
    await expect(page.getByRole("table", { name: "Runs" })).toContainText(question.name);

    // As if the database had refused it.
    await using database = await connect(metadata.login, metadata.database);
    await database.client.query(
      `UPDATE plotgres.schedule_runs SET status = 'failed', failures = 1, scheduled_for = now() + interval '1 second',
        error = 'The query failed. Someone who can edit the question can run it to see why.'
      WHERE schedule_id = (SELECT schedule_id FROM plotgres.question_schedules WHERE question_id = $1)`,
      [question.id],
    );
    await page.reload();
    await expect(row).toContainText("The query failed.");
    await screenshot(page, "schedules");
    await page.setViewportSize({ width: 390, height: 844 });
    await screenshot(page, "schedules-phone");
    await page.setViewportSize({ width: 1280, height: 720 });
    // The menu closes if the page still moves after its size changed.
    await expect(async () => {
      await row.getByRole("button").click();
      await page.getByRole("menuitem", { name: "Pause" }).click({ timeout: 2000 });
    }).toPass();
    await expect(row).toContainText("An administrator paused it.");

    await page.goto(`/questions/${question.id}`);
    await expect(strip(page)).toContainText("Old");
    await expect(strip(page)).toContainText("Paused.");
    await expect(page.getByRole("grid")).toBeVisible();
    await screenshot(page, "old-result");

    // The query of the schedule is in the history, and says so.
    await page.goto(`/activity/queries?connection=${connection.id}`);
    await expect(page.getByRole("table", { name: "Queries" })).toContainText("Scheduled");
  });

  test("nothing is stored where an administrator does not allow it", async ({ page, library }) => {
    const connection = await library.connection();
    const question = await library.question(connection, "select 1 as one");
    await library.send("PUT", `/api/questions/${question.id}/schedule`, daily);
    await page.goto(`/connections/${connection.id}`);
    await page.getByText("More rules", { exact: true }).click();
    await page.getByLabel("Do not store results").check();
    await page.getByRole("button", { name: "Save connection" }).click();
    await expect(page.getByText(/saved/).first()).toBeVisible();
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("button", { name: "Change schedule" }).click();
    await expect(
      page.getByRole("dialog").getByText("An administrator does not allow stored results for this connection."),
    ).toBeVisible();
    await screenshot(page, "schedule-refused");
  });
});
