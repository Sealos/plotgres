import type { Locator, Page } from "@playwright/test";

import { metadata } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";
import { mailTo } from "../mail.ts";
import { elsewhere } from "../people.ts";
import { connect } from "../sample.ts";

const orders = { alias: "orders", schema: "public", table: "orders" };
const month = { alias: "orders", column: "ordered_at", time_bucket: "month" };
const count = { source: orders, columns: [{ aggregate: "count" }] };
const monthly = { source: orders, columns: [month, { aggregate: "count" }], sorts: [{ column: 0 }] };
const kpi = { visualization: { type: "kpi", series: [{ column: "count", label: "Orders" }] } };
const oldest = "Jul 2024, the oldest of 24 months";
const latest = "Jun 2026, the latest of 24 months";
const result = (page: Page) => page.getByRole("region", { name: "Result", exact: true });

/** How many orders PostgreSQL counts in a month. */
async function ordersIn(library: Library, connection: { id: string }, start: string) {
  const answer = await library.export(
    connection,
    `select count(*) from orders where ordered_at >= '${start}' and ordered_at < '${start}'::date + interval '1 month'`,
  );
  return Number(answer.trim().split("\n")[1]).toLocaleString("en");
}

/** The lines in which a text stands. */
const linesOf = (text: Locator) =>
  text.evaluate((element) => {
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    const lines: { top: number; text: string }[] = [];
    for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
      for (let index = 0; index < (node.textContent ?? "").length; index++) {
        const range = document.createRange();
        range.setStart(node, index);
        range.setEnd(node, index + 1);
        const { top } = range.getBoundingClientRect();
        const last = lines.at(-1);
        if (last !== undefined && Math.abs(last.top - top) < 3) {
          last.text += range.toString();
        } else {
          lines.push({ top, text: range.toString() });
        }
      }
    }
    return lines.map((line) => line.text);
  });

/** The texts that can be seen below or beside a card. */
const outsideOf = (card: Locator) =>
  card.evaluate((element) => {
    const frame = element.getBoundingClientRect();
    const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
    const found: string[] = [];
    for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
      const range = document.createRange();
      range.selectNodeContents(node);
      let { bottom, right } = range.getBoundingClientRect();
      for (let parent = node.parentElement; parent !== null && parent !== element; parent = parent.parentElement) {
        if (getComputedStyle(parent).overflow !== "visible") {
          const box = parent.getBoundingClientRect();
          [bottom, right] = [Math.min(bottom, box.bottom), Math.min(right, box.right)];
        }
      }
      if (bottom > frame.bottom + 1 || right > frame.right + 1) {
        found.push(range.toString());
      }
    }
    return found;
  });

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("a saved number that gets a month says which one it shows, and changes only on request", async ({
    page,
    library,
  }) => {
    const connection = await library.connection({ default_access: "sql" });
    const [first, last] = [
      await ordersIn(library, connection, "2024-07-01"),
      await ordersIn(library, connection, "2026-06-01"),
    ];
    const question = await library.built(connection, count, { name: unique("Orders"), ...kpi });
    await page.goto(`/questions/${question.id}`);
    await expect(result(page).getByText("20,000", { exact: true })).toBeVisible();
    await expect(page.getByRole("note")).toHaveCount(0);
    await page.getByRole("button", { name: "Add a group" }).click();
    await page.getByRole("combobox", { name: "Add a group" }).fill("ordered_at");
    await page.keyboard.press("Enter");
    const note = page.getByRole("note").filter({ hasText: "The KPI card shows one number" });
    await expect(note).toContainText(oldest);
    await expect(result(page).getByText(first, { exact: true })).toBeVisible();
    await expect(result(page).getByText(oldest)).toBeVisible();
    await screenshot(page, "key-figure-oldest", { fullPage: false });
    // Also for somebody who looks at the rows at that moment.
    await page.getByRole("tab", { name: "Table" }).click();
    await expect(note).toBeVisible();
    await page.getByRole("tab", { name: "Chart" }).click();

    await note.getByRole("button", { name: "Show the latest" }).click();
    await expect(result(page).getByText(latest)).toBeVisible();
    await expect(result(page).getByText(last, { exact: true })).toBeVisible();
    await expect(note).toHaveCount(0);
    await page.setViewportSize({ width: 390, height: 844 });
    await screenshot(page, "key-figure-latest-phone", { fullPage: false });
  });

  // One test for each width, because all of them together take most of the time that a test has.
  for (const width of [1440, 1024, 820]) {
    test(`on the smallest cards at ${String(width)}, the number and its warning are both there, and neither covers the other`, async ({
      page,
      library,
    }) => {
      const connection = await library.connection({ default_access: "sql" });
      const time = await library.built(connection, monthly, { name: unique("Orders per month"), ...kpi });
      const long = await library.question(
        connection,
        "select date_trunc('month', ordered_at)::date as month, 1234567890 as count from orders group by 1 order by 1",
        { name: unique("A long number"), ...kpi },
      );
      const gauge = await library.question(
        connection,
        "select date_trunc('month', ordered_at)::date as month, 1234567890.12 as count from orders group by 1 order by 1",
        { name: unique("Gauge"), visualization: { ...kpi.visualization, type: "gauge", y_min: 0, y_max: 2000 } },
      );
      const names = await library.question(
        connection,
        "select status::text, 1004 as count from orders group by 1 order by 1",
        { name: unique("Names"), ...kpi },
      );
      const two = await library.question(connection, "select 5 as revenue, 1 as tax from orders limit 1", {
        name: unique("Two"),
      });
      const wide = await library.question(
        connection,
        "select date_trunc('month', ordered_at)::date as month, 12345 as count from orders group by 1 order by 1",
        { name: unique("Wide"), visualization: { ...kpi.visualization, type: "gauge", y_min: 0, y_max: 20000 } },
      );
      const chosen = await library.question(connection, "select 1234567890.12 as total_revenue from orders limit 1", {
        name: unique("Any order"),
      });
      const filtered = await library.question(connection, "select {{region}} as region", {
        name: unique("Region"),
        parameters: [{ name: "region", label: "", type: "text", default_value: null, required: false }],
      });
      const all = [
        ["Orders", time, "579"],
        ["A long number", long, "1,234,567,890"],
        ["Gauge", gauge, "1,234,567,890.12"],
        ["Any order", chosen, "1,234,567,890.12"],
      ] as const;
      const board = await library.dashboard(
        [
          ...all.flatMap(([title, question], index) => [
            { question, title, x: 3 * index, width: 2, height: 2 },
            { question, title: `${title}, wider`, x: 3 * index, y: 2, width: 3, height: 2 },
            { question, title: `${title}, higher`, x: 3 * index, y: 4, width: 2, height: 3 },
          ]),
          { question: wide, title: "A wide gauge", y: 7, width: 6, height: 2 },
          { question: names, title: "Names, wider", x: 6, y: 7, width: 3, height: 2 },
          { question: two, title: "Two numbers", x: 9, y: 7, width: 3, height: 2 },
          { question: filtered, y: 9, mappings: [{ parameter: "region", filter: "region" }] },
        ],
        {
          name: unique("Small cards"),
          filters: [{ name: "region", label: "Region", type: "text", default_value: null }],
        },
      );

      await page.setViewportSize({ width, height: 1000 });
      // With a filter that does not act on them, the cards have to say one thing more.
      for (const query of ["", "?region=North"]) {
        await page.goto(`/dashboards/${board.id}${query}`);
        for (const [name, question, number] of all) {
          for (const title of [name, `${name}, wider`, `${name}, higher`]) {
            const where = `${title} at ${String(width)} ${query}`;
            const card = page.getByRole("region", { name: title, exact: true });
            const [value, note] = [
              card.getByText(number, { exact: true }),
              card
                .getByText(/oldest|chose|unsorted/i)
                .filter({ visible: true })
                .first(),
            ];
            await expect(value, where).toBeInViewport({ ratio: 0.99 });
            await expect(note, where).toBeInViewport({ ratio: 0.99 });
            const [above, below] = [await value.boundingBox(), await note.boundingBox()];
            expect((above?.y ?? 0) + (above?.height ?? Infinity), where).toBeLessThanOrEqual((below?.y ?? 0) + 1);
            expect(
              await value.evaluate(({ scrollWidth, clientWidth }) => scrollWidth - clientWidth),
              where,
            ).toBeLessThanOrEqual(1);
            // No line ends inside of a group of digits: it would read as another number.
            for (const line of (await linesOf(value)).slice(0, -1)) {
              expect(line, where).toMatch(/,$|^[\d,]*,\d{3}$/);
            }
            // The name of a number is there as a whole or not at all.
            const label = card.getByText("Orders", { exact: true }).last();
            if (
              question !== chosen &&
              (await label.evaluate((element) => element.closest(".visually-hidden") === null))
            ) {
              await expect(label, where).toBeInViewport({ ratio: 0.99 });
            }
          }
        }
      }
      // Nothing is lost that there is room for: the label of a number, and the names of several, without which nobody knows which is which.
      await expect(
        page.getByRole("region", { name: "Names, wider", exact: true }).getByText("Orders", { exact: true }),
      ).toBeInViewport({ ratio: 0.9 });
      for (const name of ["revenue", "tax"]) {
        await expect(
          page.getByRole("region", { name: "Two numbers", exact: true }).getByText(name, { exact: true }),
        ).toBeInViewport({ ratio: 0.9 });
      }
      await screenshot(page, `small-key-figures-${String(width)}`, { fullPage: false });
      // The whole sentence is there for the keyboard.
      const short = page.getByRole("region", { name: "Orders", exact: true }).getByRole("button", { name: "Oldest" });
      await page.keyboard.press("Tab");
      await short.focus();
      await expect(
        page
          .getByRole("tooltip", { name: oldest })
          .or(page.getByRole("tooltip").filter({ hasText: oldest }))
          .first(),
      ).toBeVisible();
    });
  }

  test("what is said below a chart stays inside of a small card", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const above = await library.question(
      connection,
      "select date_trunc('month', ordered_at)::date as month, 12345 as count from orders group by 1 order by 1",
      { name: unique("Above"), visualization: { ...kpi.visualization, type: "gauge", y_min: 0, y_max: 2000 } },
    );
    const gaps =
      "select date_trunc('month', ordered_at)::date as month, count(*) as count from orders where extract(month from ordered_at) not in (3, 4) group by 1 order by 1";
    const line = await library.question(connection, gaps, { name: unique("Line"), ...chart("line", "month", "count") });
    const bar = await library.question(connection, gaps, { name: unique("Bars"), ...chart("bar", "month", "count") });
    const filtered = await library.question(connection, "select {{region}} as region", {
      name: unique("Region"),
      parameters: [{ name: "region", label: "", type: "text", default_value: null, required: false }],
    });
    const all = [
      ["Gauge", above],
      ["Line", line],
      ["Bars", bar],
    ] as const;
    const board = await library.dashboard(
      [
        ...all.flatMap(([title, question], index) => [
          { question, title, x: 3 * index, width: 2, height: 2 },
          { question, title: `${title}, wider`, x: 3 * index, y: 2, width: 3, height: 2 },
        ]),
        { question: filtered, y: 4, mappings: [{ parameter: "region", filter: "region" }] },
      ],
      { name: unique("Captions"), filters: [{ name: "region", label: "Region", type: "text", default_value: null }] },
    );
    for (const width of [1440, 1024, 820]) {
      await page.setViewportSize({ width, height: 900 });
      // The note about a filter leaves the least room.
      await page.goto(`/dashboards/${board.id}?region=North`);
      for (const [name] of all) {
        for (const title of [name, `${name}, wider`]) {
          const card = page.getByRole("region", { name: title, exact: true });
          const said = card.getByText(/^The number is above|have no rows/);
          await expect(said).toBeAttached();
          expect(await outsideOf(card), `${title} at ${String(width)}`).toEqual([]);
        }
        await expect(
          page.getByRole("region", { name: "Gauge", exact: true }).getByText("12,345", { exact: true }),
        ).toBeInViewport({ ratio: 0.99 });
      }
      for (const [name] of all) {
        // What has no room can be scrolled to, and then a whole line of it can be read.
        for (const title of [name, `${name}, wider`]) {
          const said = page
            .getByRole("region", { name: title, exact: true })
            .getByText(/^The number is above|have no rows/);
          expect(
            await said.evaluate((element) => {
              element.scrollIntoView({ block: "start" });
              const line = Number.parseFloat(getComputedStyle(element).lineHeight);
              let [top, bottom] = [element.getBoundingClientRect().top, element.getBoundingClientRect().bottom];
              for (let parent = element.parentElement; parent !== null; parent = parent.parentElement) {
                if (getComputedStyle(parent).overflowY !== "visible") {
                  [top, bottom] = [
                    Math.max(top, parent.getBoundingClientRect().top),
                    Math.min(bottom, parent.getBoundingClientRect().bottom),
                  ];
                }
              }
              return (bottom - top) / line;
            }),
            `${title} at ${String(width)}`,
          ).toBeGreaterThanOrEqual(0.95);
        }
      }
    }
  });

  test("the oldest month is named on a dashboard and in an email", async ({ page, library, browser }) => {
    // An instance looks for what is due only once a minute.
    test.setTimeout(240_000);
    const connection = await library.connection({ default_access: "sql" });
    const first = await ordersIn(library, connection, "2024-07-01");
    const question = await library.built(connection, monthly, { name: unique("Orders per month"), ...kpi });
    const sql = await library.question(
      connection,
      "select date_trunc('month', ordered_at)::date as month, count(*) as count from orders group by 1 order by 1 desc",
      { name: unique("In SQL"), ...kpi },
    );
    const board = await library.dashboard(
      [
        { question, title: "Orders", width: 3, height: 3 },
        { question, title: "Small", x: 3, width: 3, height: 2 },
        { question: sql, title: "Newest first", x: 6, width: 3, height: 3 },
      ],
      { name: unique("Key figures") },
    );

    await page.goto(`/dashboards/${board.id}`);
    for (const title of ["Orders", "Small"]) {
      const card = page.getByRole("region", { name: title, exact: true });
      await expect(card.getByText(first, { exact: true })).toBeInViewport({ ratio: 1 });
      await expect(card.getByText(oldest)).toBeInViewport({ ratio: 1 });
    }
    await expect(page.getByRole("region", { name: "Newest first", exact: true }).getByText(latest)).toBeVisible();
    await screenshot(page, "key-figures", { fullPage: false });

    const name = unique("Key figures");
    const recipient = `${name.replaceAll(" ", ".").toLowerCase()}@example.com`;
    await library.send("POST", `/api/dashboards/${board.id}/reports`, {
      name,
      schedule: { frequency: "daily", time: "07:00", time_zone: "Europe/Rome" },
      filters: {},
      include_files: false,
      destinations: [{ channel: "email", recipient }],
    });
    await using database = await connect(metadata.login, metadata.database);
    await database.client.query(
      `UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'
      WHERE id = (SELECT schedule_id FROM plotgres.reports WHERE name = $1)`,
      [name],
    );
    await expect
      .poll(
        async () =>
          (
            await database.client.query(
              "SELECT FROM plotgres.report_runs r JOIN plotgres.reports o ON o.schedule_id = r.report_id WHERE o.name = $1",
              [name],
            )
          ).rows.length,
        { timeout: 120_000, intervals: [2000] },
      )
      .toBe(1);
    const mail = await mailTo(recipient);
    expect(mail.text.replaceAll("\r", "")).toContain(`Orders: ${first}\n${oldest}`);
    expect(mail.text).toContain(latest);
    await using somebody = await elsewhere(browser);
    await somebody.page.setContent(mail.html);
    await expect(somebody.page.getByText(oldest)).toHaveCount(2);
    await screenshot(somebody.page, "key-figures-email");
  });
});
