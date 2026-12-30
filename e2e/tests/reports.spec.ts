import type { Page } from "@playwright/test";

import { metadata, url } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, listed, unique } from "../library.ts";
import { mailTo } from "../mail.ts";
import { connect } from "../sample.ts";

const row = (page: Page, name: string) => page.getByRole("table", { name: "Reports" }).getByRole("row", { name });
const phone = { width: 390, height: 844 };
const desktop = { width: 1280, height: 720 };

/** Lets the next time of a report come. An instance looks once a minute. */
async function passTime(name: string) {
  await using database = await connect(metadata.login, metadata.database);
  await database.client.query(
    `UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'
      WHERE id = (SELECT schedule_id FROM plotgres.reports WHERE name = $1)`,
    [name],
  );
}

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a report is previewed, tested, saved and sent by email", async ({ page, library, browser, browserErrors }) => {
    browserErrors.expect(/status of 422/);
    // The script of the fixtures, which looks for errors, cannot run in the email either.
    browserErrors.expect(/Blocked script execution in 'about:srcdoc'/);
    // An instance looks for what is due only once a minute.
    test.setTimeout(240_000);
    const connection = await library.connection({ default_access: "view" });
    const hidden = await library.connection({ default_access: "none" });
    const status = { parameters: [{ name: "country", label: "", type: "text", default_value: null, required: false }] };
    const where = "WHERE country::text = coalesce({{country}}, country::text)";
    const customers = await library.question(
      connection,
      `SELECT count(*) AS customers, count(*) FILTER (WHERE newsletter) AS newsletter FROM customers ${where}`,
      { name: unique("Customers"), ...status },
    );
    const interests = await library.question(
      connection,
      `SELECT interest, count(*) AS customers FROM customers, unnest(interests) AS interest ${where} GROUP BY 1 ORDER BY 2 DESC, 1`,
      { name: unique("Customers by interest"), ...status, ...chart("bar", "interest", "customers") },
    );
    const months = await library.question(
      connection,
      "SELECT date_trunc('month', ordered_at)::date AS month, count(*) AS orders FROM orders GROUP BY 1 ORDER BY 1",
      { name: unique("Orders by month"), ...chart("line", "month", "orders") },
    );
    const shares = await library.question(
      connection,
      `SELECT CASE WHEN newsletter THEN 'With newsletter' ELSE 'Without' END AS kind, count(*) AS customers FROM customers ${where} GROUP BY 1`,
      { name: unique("Newsletter"), ...status, ...chart("pie", "kind", "customers") },
    );
    const broken = await library.question(connection, "SELECT 1 / 0 AS broken", { name: unique("Margin") });
    const secret = await library.question(hidden, "SELECT 1", { name: unique("Salaries") });
    const mappings = [{ parameter: "country", filter: "country" }];
    const board = await library.dashboard(
      [
        { body: "Good morning! These are the numbers of the week.", y: 0, width: 12, height: 2 },
        { question: customers, y: 2, mappings },
        { question: interests, y: 6, mappings },
        { question: months, y: 10 },
        { question: shares, y: 22, mappings },
        { question: broken, y: 14 },
        { question: secret, y: 18 },
      ],
      {
        name: unique("Customers and orders"),
        filters: [{ name: "country", label: "Country", type: "text", default_value: null }],
      },
    );
    const name = unique("Monday numbers");
    const recipient = `${name.replaceAll(" ", ".").toLowerCase()}@example.com`;
    await page.goto(`/dashboards/${board.id}?country=IT`);
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await screenshot(page, "dashboard-menu");
    await page.getByRole("menuitem", { name: "Reports" }).click();
    await page.getByRole("button", { name: "New report" }).click();
    const dialog = page.getByRole("dialog", { name: "Reports" });
    await expect(dialog.getByLabel("Country")).toHaveValue("IT");
    await expect(dialog.getByText("Recipients may have no access to Plotgres")).toBeVisible();
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await screenshot(page, "report-form");
    // A click outside asks once.
    await page.mouse.click(5, 5);
    await expect(page.getByRole("alertdialog")).toHaveCount(1);
    await page
      .getByRole("alertdialog", { name: "Leave without saving?" })
      .getByRole("button", { name: "Cancel" })
      .click();
    await expect(dialog.getByLabel("Name", { exact: true })).toHaveValue(name);
    await dialog.getByLabel("Add a CSV file for each result").check();
    await dialog.getByRole("button", { name: "Preview" }).click();
    const preview = page.getByRole("dialog", { name: "Preview" });
    const email = preview.frameLocator('iframe[title="Email"]');
    await expect(email.getByRole("heading", { name: board.name })).toBeVisible();
    await expect(email.getByRole("heading", { name: interests.name })).toBeVisible();
    await expect(
      email.getByRole("img", { name: `${months.name}. Line chart of orders by month, with 24 points.` }),
    ).toBeVisible();
    await expect(email.getByRole("img", { name: `${interests.name}. Bar chart` })).toBeVisible();
    await expect(preview.getByRole("group", { name: "Missing cards" })).toContainText("The query failed.");
    await expect(email.getByText("22012")).toHaveCount(0);
    await expect(preview.getByText(`${customers.name}.csv`)).toBeVisible();
    await screenshot(page, "report-preview");
    await page.setViewportSize(phone);
    await screenshot(page, "report-preview-phone");
    await page.setViewportSize(desktop);
    await preview.getByRole("button", { name: "Close", exact: true }).click();
    await dialog.getByRole("button", { name: "Send a test to me" }).click();
    await expect(dialog.getByText(/^Sent to /)).toBeVisible();

    await dialog.getByLabel("Email addresses").fill("someone@example.org");
    await dialog.getByRole("button", { name: "Save report" }).click();
    await expect(
      dialog.getByText("The settings of Plotgres do not allow messages to someone@example.org."),
    ).toBeVisible();
    await dialog.getByLabel("Email addresses").fill(recipient);
    await page.setViewportSize(phone);
    await screenshot(page, "report-form-phone");
    await page.setViewportSize(desktop);
    await dialog.getByRole("button", { name: "Save report" }).click();
    await expect(row(page, name)).toContainText("Not sent yet");
    await screenshot(page, "reports-of-a-dashboard");
    await dialog.getByRole("button", { name: "Close", exact: true }).click();

    await passTime(name);
    await expect
      .poll(
        async () => {
          await page.goto("/reports");
          return row(page, name).textContent();
        },
        { timeout: 120_000, intervals: [2000] },
      )
      .toContain("2 cards are missing");
    const mail = await mailTo(recipient);
    expect(mail.subject).toBe(name);
    expect(mail.text).toContain("Country: IT");
    expect(mail.text).toMatch(/customers: \d+/);
    expect(mail.text).toMatch(/[▁▂▃▄▅▆▇█]{10}/);
    expect(mail.text).toContain("Good morning!");
    expect(mail.text).toContain("Its query failed or took too long.");
    expect(mail.text).toContain("The owner of this report has no access to it.");
    expect(mail.text).not.toContain(secret.name);
    expect(mail.text).toContain(`${url}/dashboards/${board.id}?country=IT`);
    // The pictures are in the message, and a program loads nothing to show it.
    expect(mail.html).not.toMatch(/<script|url\(|src="(?!cid:)/i);
    const addresses = [...mail.html.matchAll(/src="cid:([^"]+)"/g)].map(([, address = ""]) => address);
    expect(addresses).toHaveLength(3);
    expect([...mail.pictures.keys()].sort()).toEqual([...addresses].sort());
    const shown = mail.html.replaceAll(/cid:([^"]+)/g, (_, address: string) => mail.pictures.get(address) ?? "");
    expect(mail.files).not.toContain("chart-1.png");
    expect(mail.files).toContain(`${interests.name}.csv`);
    // What a mail program shows, without any request.
    for (const [size, viewport] of [
      ["wide", { width: 900, height: 1200 }],
      ["narrow", phone],
    ] as const) {
      const context = await browser.newContext({ viewport, javaScriptEnabled: false, offline: true });
      const program = await context.newPage();
      await program.setContent(shown);
      await expect(program.getByRole("link", { name: "Open the dashboard" })).toBeVisible();
      for (const image of await program.getByRole("img").all()) {
        await expect
          .poll(() =>
            image
              .boundingBox()
              .then((box) => (box?.width ?? 0) > 300 && box !== null && box.x + box.width <= viewport.width),
          )
          .toBe(true);
      }
      await screenshot(program, `email-${size}`);
      await context.close();
    }

    await row(page, name)
      .getByRole("button", { name: `Actions for ${name}` })
      .click();
    await page.getByRole("menuitem", { name: "History" }).click();
    await expect(page.getByRole("table", { name: "Runs" })).toContainText(`${recipient}: sent`);
    await screenshot(page, "report-history");
    await page.getByRole("button", { name: "Close", exact: true }).click();
    // What was found is gone once it is sent.
    await using database = await connect(metadata.login, metadata.database);
    const { rows } = await database.client.query(
      "SELECT FROM plotgres.report_contents p JOIN plotgres.report_runs r ON r.id = p.run_id JOIN plotgres.reports o ON o.schedule_id = r.report_id WHERE o.name = $1",
      [name],
    );
    expect(rows).toHaveLength(0);
  });
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("an email has pictures of funnels, gauges, box plots and countries", async ({ library, browser }) => {
    const connection = await library.connection();
    const steps =
      "SELECT * FROM (VALUES (1, 'Visited', 2000), (2, 'Basket', 500), (3, 'Paid', 400)) AS t (n, step, people) ORDER BY n";
    const gauge = {
      visualization: {
        type: "gauge",
        y_min: 0,
        y_max: 100,
        series: [{ column: "score", label: "Score" }],
        goals: [{ label: "Goal", value: 90, column: null, right_axis: false }],
        ranges: [
          { from: 0, label: "Low", color: "red" },
          { from: 50, label: "Good", color: "green" },
        ],
      },
    };
    const joins = [
      {
        type: "inner",
        left_alias: "orders",
        alias: "customers",
        schema: "public",
        table: "customers",
        left_columns: ["customer_id"],
        right_columns: ["id"],
      },
      {
        type: "inner",
        left_alias: "orders",
        alias: "lines",
        schema: "public",
        table: "order_lines",
        left_columns: ["id"],
        right_columns: ["order_id"],
      },
    ];
    const spread = {
      source: { alias: "orders", schema: "public", table: "orders" },
      joins,
      columns: [{ alias: "customers", column: "country" }],
      filters: [],
      box: { alias: "lines", column: "unit_price" },
    };
    const board = await library.dashboard(
      [
        {
          question: await library.question(connection, steps, {
            name: unique("Steps"),
            ...chart("funnel", "step", "people"),
          }),
        },
        {
          question: await library.question(connection, "SELECT 72 AS score", { name: unique("Score"), ...gauge }),
          y: 4,
        },
        {
          question: await library.built(connection, spread, {
            name: unique("Prices"),
            visualization: { type: "boxplot", x_column: "country", series: [] },
          }),
          y: 8,
        },
        {
          question: await library.question(
            connection,
            "SELECT country, count(*) AS customers FROM customers GROUP BY 1 UNION ALL SELECT 'Atlantis', 1",
            { name: unique("Countries"), ...chart("regions", "country", "customers") },
          ),
          y: 12,
        },
      ],
      { name: unique("More kinds") },
    );
    const { html } = await library.send<{ html: string }>("POST", `/api/dashboards/${board.id}/reports/preview`, {
      name: "More kinds",
      schedule: { frequency: "daily", time: "07:00", time_zone: "Europe/Rome" },
      filters: {},
      include_files: false,
      destinations: [],
    });
    for (const [size, viewport] of [
      ["wide", { width: 900, height: 1200 }],
      ["narrow", phone],
    ] as const) {
      const context = await browser.newContext({ viewport, javaScriptEnabled: false, offline: true });
      const program = await context.newPage();
      await program.setContent(html);
      await expect(
        program.getByRole("img", {
          name: "with 3 steps: Visited 2,000, Basket 500 (25% of the first step), Paid 400 (20% of the first step, 80% of the step before).",
        }),
      ).toBeVisible();
      await expect(
        program.getByRole("img", {
          name: "Gauge of Score: 72, between 0 and 100. It is in the range Good: 50 to 100. Its ranges are Low: 0 to 50, Good: 50 to 100. Goal: 90.",
        }),
      ).toBeVisible();
      await expect(
        program.getByRole("img", { name: /Box plot, Median of unit price by country\. .*: median [\d.]+, half from/ }),
      ).toBeVisible();
      await expect(
        program.getByRole("img", { name: /Map of regions, customers by country, the largest first\./ }),
      ).toBeVisible();
      await expect(program.getByText(/no country is called "Atlantis"/)).toBeVisible();
      await expect(program.getByRole("columnheader", { name: "Number of outliers" })).toBeAttached();
      await expect(program.getByText("{}")).toHaveCount(0);
      // A wide screen has room for the whole table, and a narrow one scrolls only the table.
      expect(await program.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(viewport.width);
      if (size === "wide") {
        const box = await program.getByRole("table").filter({ hasText: "Number of outliers" }).last().boundingBox();
        expect((box?.x ?? 0) + (box?.width ?? Infinity)).toBeLessThanOrEqual(24 + 720);
      }
      await screenshot(program, `email-more-kinds-${size}`);
      await context.close();
    }
  });

  test("the reports of everybody are listed, and one is paused", async ({ page, library }) => {
    const connection = await library.connection();
    const board = await library.dashboard([{ question: await library.question(connection, "SELECT 1 AS one") }], {
      name: unique("Board"),
    });
    const name = unique("Every morning");
    await library.send("POST", `/api/dashboards/${board.id}/reports`, {
      name,
      schedule: { frequency: "daily", time: "07:00", time_zone: "Europe/Rome" },
      filters: {},
      include_files: false,
      destinations: [{ channel: "email", recipient: "someone@example.com" }],
    });
    await page.goto(listed("dashboards", board.name));
    await expect(page.getByRole("link", { name: board.name })).toBeVisible(); // Keys do nothing before the page is there.
    await page.keyboard.press("g");
    await page.keyboard.press("r");
    await expect(page).toHaveURL(/\/reports$/);
    await page.getByLabel("Search reports").fill(name);
    await expect(row(page, name)).toContainText("Every day at 07:00, Europe/Rome");
    await row(page, name)
      .getByRole("button", { name: `Actions for ${name}` })
      .click();
    await page.getByRole("menuitem", { name: "Pause" }).click();
    await expect(row(page, name)).toContainText("The owner paused it.");
    await page.getByLabel("Search reports").fill("");
    await screenshot(page, "reports-administrator");
    await page.setViewportSize(phone);
    await screenshot(page, "reports-phone");
  });
});
