import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { type BrowserContext, expect, type Locator, type Page, type Request, test } from "@playwright/test";

const demo = "/demo/";
const note = (page: Page) => page.getByRole("complementary", { name: "About this demo" });
const chart = (page: Page, card: string) =>
  page
    .getByRole("region", { name: card, exact: true })
    .getByRole("img")
    .or(page.getByRole("region", { name: card, exact: true }).getByRole("list", { name: /^Bar chart/ }));
/** Those of the tab that opens first. */
const charts = ["Revenue by month", "Revenue by country", "Orders by channel"];
const title = (page: Page, name: string) => page.getByRole("heading", { name, exact: true, level: 1 });
/** Not the tab of the same name, nor what the list beside the page has. */
const goTo = (page: Page, name: string) =>
  page.getByRole("navigation", { name: "Main" }).getByRole("link", { name }).click();
/** The table, because the list beside a page can still be there for a moment. */
const questions = (page: Page) => page.getByRole("table", { name: "Questions" });
const editor = (page: Page) => page.getByRole("textbox", { name: /^SQL of/ });

/** Problems in the browser and requests to other hosts, which fail the test. */
async function watch(context: BrowserContext, baseURL = ""): Promise<string[]> {
  const problems: string[] = [];
  context.on("console", (message) => {
    // GitHub Pages answers with 404 for a page inside the demo, and then the demo opens it.
    // Firefox reports a request that the app gave up, because the demo makes its answer.
    const harmless = /status of 404|Failed to read data from the ReadableStream: .AbortError/;
    if (message.type() === "error" && !harmless.test(message.text())) {
      problems.push(message.text());
    }
  });
  context.on("weberror", (error) => {
    // Safari reports it when the app draws a chart in its new size a frame later, which is harmless.
    if (!String(error.error()).includes("ResizeObserver loop")) {
      problems.push(String(error.error()));
    }
  });
  context.on("request", (request) => {
    const url = new URL(request.url());
    if (!["blob:", "data:"].includes(url.protocol) && url.origin !== baseURL) {
      problems.push(`a request to ${request.url()}`);
    }
    if (url.pathname.startsWith("/api/")) {
      problems.push(`a request for the server left the browser: ${request.url()}`);
    }
  });
  await context.exposeFunction("reportPolicyViolation", (violation: string) => {
    problems.push(violation);
  });
  await context.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (event) => {
      (window as unknown as { reportPolicyViolation: (text: string) => void }).reportPolicyViolation(
        `${event.violatedDirective} blocked ${event.blockedURI}`,
      );
    });
  });
  return problems;
}

let problems: string[];
test.beforeEach(async ({ context, baseURL }) => {
  problems = await watch(context, baseURL);
});
test.afterEach(() => {
  expect(problems).toEqual([]);
});

const openTab = (page: Page, name: string) => page.getByRole("tab", { name, exact: true }).click();

async function openEditor(page: Page) {
  await goTo(page, "Connections");
  await page.getByRole("link", { name: "Write SQL on Shop" }).click();
}

async function writeAndRun(page: Page, sql: string) {
  await editor(page).focus(); // The list of suggestions can be in the way of a click.
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
  await page.getByRole("button", { name: "Run", exact: true }).click();
}

/** Not at once: PGlite is only made again if it already works on the query, and a press right after the start can be sooner. */
async function cancelWhatRuns(page: Page) {
  await expect(page.getByText(/^running for [1-9]/)).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
}

async function save(page: Page, name: string) {
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("textbox", { name: "Name" }).fill(name);
  await page.getByRole("button", { name: "Save question" }).click();
  await expect(page).toHaveURL(/\/demo\/questions\/[\da-f-]{36}$/);
}

/** In the order of web/demo/src/server.worker.ts. */
const databases = ["plotgres", "shop", "support"] as const;
type Execute = (index: number, message: Uint8Array, onData: (bytes: Uint8Array) => void) => Promise<void>;

/**
 * Runs SQL in the data of Plotgres, in the shop or in its support, and returns the answer as text.
 * The server asks each database one thing after the other. This comes in between when it asks
 * nothing, and lets it wait meanwhile. Otherwise one would get the answer of the other.
 */
async function runInPGlite(page: Page, database: (typeof databases)[number], sql: string): Promise<string> {
  const worker = page.workers().find((candidate) => candidate.url().includes("server.worker"));
  const answer = await worker?.evaluate(
    async ([index, text]) => {
      const { plotgresDemo } = globalThis as unknown as { plotgresDemo: { execute: Execute } };
      const { execute } = plotgresDemo;
      let running = 0;
      let quietSince = performance.now();
      let ownAnswer: Promise<unknown> | undefined;
      plotgresDemo.execute = async (...asked) => {
        await ownAnswer?.catch(() => undefined);
        running++;
        try {
          await execute(...asked);
        } finally {
          running--;
          quietSince = performance.now();
        }
      };
      while (running > 0 || performance.now() - quietSince < 1000) {
        await new Promise((resolve) => setTimeout(resolve, 20));
      }
      // The message "Query" of the PostgreSQL protocol.
      const query = new TextEncoder().encode(`Q\0\0\0\0${text}\0`);
      new DataView(query.buffer).setInt32(1, query.length - 1);
      let received = "";
      try {
        ownAnswer = execute(index, query, (bytes) => {
          received += new TextDecoder().decode(bytes);
        });
        await ownAnswer;
      } finally {
        plotgresDemo.execute = execute;
      }
      return received;
    },
    [databases.indexOf(database), sql] as const,
  );
  if (answer === undefined || answer.includes("SERROR")) {
    throw new Error(`PGlite answered: ${String(answer)}`);
  }
  return answer;
}

test("the note stays above the app when a long dashboard scrolls", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 700 });
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(chart(page, "Orders by channel")).toBeVisible();
  await page.evaluate(() => {
    window.scrollTo(0, document.documentElement.scrollHeight);
  });
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(100);
  const below = await note(page).evaluate((element) => element.getBoundingClientRect().bottom);
  const rail = await page.getByRole("navigation", { name: "Main" }).evaluate((element) => {
    let outer = element;
    while (getComputedStyle(outer).position !== "sticky" && outer.parentElement !== null) {
      outer = outer.parentElement;
    }
    const { top, bottom } = outer.getBoundingClientRect();
    return { top, bottom };
  });
  // At the very end of a page, what sticks can go up by a pixel or two.
  expect(Math.abs(rail.top - below)).toBeLessThan(2);
  expect(Math.abs(rail.bottom - 700)).toBeLessThan(2);
});

test("somebody tries it, comes back, and starts again", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Try the demo" }).click();
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(note(page)).toContainText("Your changes stay here.");
  for (const card of charts) {
    await expect(chart(page, card)).toBeVisible();
  }

  await test.step("see every kind of chart, on the tabs", async () => {
    const shown = (name: string) => page.getByRole("region", { name, exact: true });
    await expect(shown("Revenue last month").getByText(/from €[\d,]+, the month before$/)).toBeVisible();
    await openTab(page, "Sales");
    await expect(
      shown("Orders per day")
        .getByRole("toolbar", { name: "Events" })
        .getByRole("button", { name: /New packaging/ }),
    ).toBeVisible();
    await expect(chart(page, "Revenue by month and category")).toBeVisible();
    await expect(
      shown("Order value by country")
        .getByRole("listitem")
        .filter({ hasText: /^Germany.*Median €/ }),
    ).toBeVisible();
    await expect(shown("Revenue by country on a map").getByRole("application", { name: /places/ })).toBeVisible();
    await openTab(page, "Customers");
    await expect(chart(page, "New customers per month")).toBeVisible();
    await expect(shown("Customers on a map").getByRole("application", { name: /places/ })).toBeVisible();
    await expect(
      shown("Repeat customers").getByRole("table").getByRole("rowheader", { name: "Average" }),
    ).toBeVisible();
    await openTab(page, "Delivery");
    await expect(
      shown("Delivery rate")
        .getByText(/^(Too few|Fair|Good): /)
        .first(),
    ).toBeVisible();
    await expect(
      shown("Order funnel")
        .getByRole("listitem")
        .filter({ hasText: /^Arrived.* of the step before$/ }),
    ).toBeVisible();
  });

  await test.step("filter the dashboard", async () => {
    await page.getByRole("button", { name: "Country: No filter" }).click();
    const list = page.getByRole("dialog", { name: "Country" });
    await expect(list.getByRole("option")).toHaveText([
      "Austria",
      "France",
      "Germany",
      "Italy",
      "Netherlands",
      "Spain",
    ]);
    await list.getByRole("option", { name: "Italy" }).click();
    await expect(page).toHaveURL(/[?&]country=Italy\b/);
    const toSend = page.getByRole("region", { name: "Orders to send" });
    await expect(toSend.getByRole("gridcell", { name: "Italy" }).first()).toBeVisible();
    await expect(toSend.getByRole("gridcell", { name: "Germany" })).toHaveCount(0);
  });

  await test.step("write SQL", async () => {
    await goTo(page, "Connections");
    await expect(page.getByText("it can only use these databases")).toBeVisible();
    await page.getByRole("link", { name: "Write SQL on Shop" }).click();
    // The data ends today.
    await writeAndRun(
      page,
      "select current_user as who, max(ordered_at) > now() - interval '1 day' as fresh from orders",
    );
    await expect(page.getByRole("gridcell", { name: "plotgres_reader" })).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "true" })).toBeVisible();
    await save(page, "My SQL");
  });

  await test.step("build a question", async () => {
    await goTo(page, "Connections");
    await page.getByRole("link", { name: "New question on Shop" }).click();
    await page.getByRole("combobox", { name: "Search tables" }).fill("products");
    await page.getByRole("option", { name: /^products/ }).click();
    await expect(page.getByText(/^12 rows in/)).toBeVisible();
    await save(page, "My products");
  });

  await test.step("change the dashboard", async () => {
    await goTo(page, "Dashboards");
    await page.getByRole("main").getByRole("table").getByRole("link", { name: "Coffee and tea" }).click();
    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "Add question" }).click();
    await page.getByRole("dialog").getByRole("checkbox", { name: "My products" }).check();
    await page.getByRole("button", { name: "Add 1 question" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}\?tab-id=[\da-f-]{36}$/);
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
  });

  // The address of the dashboard is inside the demo, so 404.html has to lead back to it.
  await page.reload();
  await expect(
    page.getByRole("region", { name: "My products" }).getByRole("gridcell", { name: "House blend" }),
  ).toBeVisible();
  await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}\?tab-id=[\da-f-]{36}$/);

  // The browser does not ask about unsaved changes, because everything is deleted anyway.
  await page.getByRole("link", { name: "Edit" }).click();
  await page.getByRole("button", { name: "Add text" }).click();
  const text = page.getByRole("dialog", { name: "Add text" });
  await text.getByRole("textbox").last().fill("Not saved");
  await text.getByRole("button", { name: "Add text" }).click();
  page.on("dialog", (dialog) => {
    problems.push(`the browser asked: ${dialog.type()}`);
    void dialog.dismiss();
  });
  await note(page).getByRole("button", { name: "Start again" }).click();
  await page.getByRole("dialog", { name: "Start again?" }).getByRole("button", { name: "Start again" }).click();
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await goTo(page, "Questions");
  await expect(questions(page).getByRole("link", { name: "Orders to send" })).toBeVisible();
  await expect(page.getByRole("link", { name: "My SQL" })).toHaveCount(0);
});

test("the database is protected, shows its plans, and survives a query that is stopped", async ({ page }) => {
  await page.goto(demo);
  await openEditor(page);
  await writeAndRun(page, "delete from orders");
  await expect(page.getByText("cannot execute DELETE in a read-only transaction")).toBeVisible();

  await writeAndRun(page, "select count(*) from generate_series(1, 5000000000)");
  await cancelWhatRuns(page);
  await expect(page.getByText(/^Cancelled after/)).toBeVisible();
  // PGlite starts again, with the same shop.
  await writeAndRun(page, "select count(*) as products from products");
  await expect(page.getByRole("gridcell", { name: "12" })).toBeVisible();

  await page.getByRole("button", { name: "Explain" }).click();
  await page.getByRole("menuitem", { name: /ANALYZE/ }).click();
  await expect(page.getByRole("table", { name: "Steps of the plan" })).toContainText("products");
});

test("periods, lists and optional parts work as with a server", async ({ page }) => {
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  const id = await page.evaluate(async () => {
    const send = async (path: string, body?: object) => {
      const answer = await fetch(
        path,
        body === undefined
          ? {}
          : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) },
      );
      const text = await answer.text();
      if (!answer.ok) {
        throw new Error(`${path}: ${text}`);
      }
      return JSON.parse(text) as { id: string; connections: { id: string }[] };
    };
    const connection = (await send("/api/connections")).connections[0]?.id;
    const parameter = (name: string, type: string, more: object = {}) => ({
      name,
      label: "",
      type,
      default_value: null,
      required: false,
      ...more,
    });
    const question = await send("/api/questions", {
      connection_id: connection,
      name: "Customers who ordered",
      description: "",
      kind: "sql",
      visualization: { type: "table" },
      sql: `select c.country, c.name from customers c where true [[ and c.country = any({{countries}}) ]] [[ and c.id::text = {{customer}} ]]
        [[ and exists (select from orders o where o.customer_id = c.id and o.ordered_at >= {{when.start}} and o.ordered_at < {{when.end}}) ]] order by 1, 2`,
      parameters: [
        parameter("countries", "text", { multiple: true }),
        parameter("customer", "text"),
        parameter("when", "period"),
      ],
    });
    const column = (value_column: string, more: object = {}) => ({
      from: "column",
      only: true,
      connection_id: connection,
      schema: "public",
      table: "customers",
      value_column,
      ...more,
    });
    const filter = (name: string, label: string, type: string, more: object) => ({
      name,
      label,
      type,
      default_value: null,
      ...more,
    });
    return (
      await send("/api/dashboards", {
        name: "Customers",
        description: "",
        cards: [
          {
            kind: "question",
            question_id: question.id,
            x: 0,
            y: 0,
            width: 12,
            height: 6,
            mappings: ["countries", "customer", "when"].map((name) => ({ parameter: name, filter: name })),
          },
        ],
        filters: [
          filter("countries", "Countries", "text", { multiple: true, choices: column("country") }),
          filter("customer", "Customer", "text", {
            choices: column("id", { depends_on: [{ on: "countries", target: "country" }] }),
          }),
          filter("when", "Ordered", "period", { default_value: "last-2-years-including-current" }),
        ],
      })
    ).id;
  });
  await page.goto(`${demo}dashboards/${id}`);
  const cells = (name: string) =>
    page.getByRole("region", { name: "Customers who ordered" }).getByRole("gridcell", { name, exact: true });
  const filters = page.getByRole("form", { name: "Filters" });
  await expect(cells("Austria").or(cells("Germany")).first()).toBeVisible();

  const choose = async (filter: string, option: string) => {
    await filters.getByRole("button", { name: new RegExp(`^${filter}: `) }).click();
    await page.getByRole("dialog", { name: filter }).getByRole("option", { name: option, exact: true }).click();
  };
  await choose("Countries", "Italy");
  await page.getByRole("button", { name: "Done" }).click();
  await expect(cells("Italy").first()).toBeVisible();
  await expect(cells("Germany")).toHaveCount(0);
  await filters.getByRole("button", { name: "Customer: No filter" }).click();
  await page.getByRole("dialog", { name: "Customer" }).getByRole("option").first().click();
  await expect(cells("Italy")).toHaveCount(1);
  // Another country takes the customer away.
  await choose("Countries", "Italy");
  await page.getByRole("dialog", { name: "Countries" }).getByRole("option", { name: "Germany", exact: true }).click();
  await page.getByRole("button", { name: "Done" }).click();
  await expect(filters).toContainText("Taken away, because the list does not have it any more");
  await expect(cells("Germany").first()).toBeVisible();
  await expect(page).toHaveURL(/\?countries=Germany$/);
  await filters.getByRole("button", { name: /^Ordered: / }).click();
  await page.getByRole("button", { name: "This year", exact: true }).click();
  await expect(page).toHaveURL(/when=this-year/);
  await expect(filters).toContainText(/1 Jan \d{4}/);
});

test("a scheduled question keeps its result, and nothing of the account fails", async ({ page }) => {
  await page.goto(demo);
  await goTo(page, "Questions");
  await page.getByRole("link", { name: "Revenue by country", exact: true }).first().click();
  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Schedule" }).click();
  const dialog = page.getByRole("dialog", { name: "Schedule" });
  await dialog.getByLabel("Run it").selectOption("Every day");
  await dialog.getByRole("button", { name: "Save schedule" }).click();
  const schedule = page.getByRole("group", { name: "Schedule" });
  await expect(schedule).toContainText("Next run:");
  const drawing = page.getByRole("list", { name: /^Bar chart.* with 6 points/ });
  await page.reload();
  await expect(drawing).toBeVisible();
  // This run was stored, for whoever opens it next.
  await goTo(page, "Questions");
  await page.getByRole("link", { name: "Revenue by country", exact: true }).first().click();
  await expect(schedule).toContainText(/From \d\d:\d\d today/);
  await expect(drawing).toBeVisible();

  await page.getByRole("button", { name: "Account: Visitor" }).click();
  await expect(page.getByRole("menuitem", { name: "Sign out" })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "Your account" }).click();
  await expect(title(page, "Your account")).toBeVisible();
  // The choice of colours is stored as everything else, and is there again at once.
  const themes = page.getByRole("list", { name: "Themes" });
  const accent = () =>
    page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue("--color-accent"));
  await themes.getByRole("button", { name: "Fjord", exact: true }).click();
  await expect(themes.getByRole("button", { name: "Fjord", pressed: true })).toBeVisible();
  await page.reload();
  expect(await accent()).toContain("#a8d1f7");
  await expect(themes.getByRole("button", { name: "Fjord", pressed: true })).toBeVisible();
});

test("an alert reads the latest month by the clock of the shop, and everybody sees a dashboard", async ({ page }) => {
  await page.goto(demo);
  await goTo(page, "Questions");
  await page.getByRole("link", { name: "New customers per month" }).first().click();
  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Alerts" }).click();
  await page.getByRole("button", { name: "New alert" }).click();
  const dialog = page.getByRole("dialog", { name: "Alerts" });
  await dialog.getByLabel("Upper limit").fill("1000000");
  await expect(dialog.getByLabel("Row", { exact: true })).not.toHaveValue("");
  await dialog.getByRole("button", { name: "Try it" }).click();
  await expect(dialog.getByText(/^The condition is not met now\. .* \(not over yet\)\.$/)).toBeVisible();
  await dialog.getByLabel("Row", { exact: true }).selectOption("");
  await expect(dialog.getByText(/^The first row is the oldest one by /)).toBeVisible();
  await dialog.getByRole("button", { name: "Try it" }).click();
  await expect(dialog.getByText(/^The condition is not met now\. .*, the first row\.$/)).toBeVisible();

  // The visitor is the only person, so nobody is left out.
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await page.getByRole("button", { name: "Share" }).click();
  await expect(
    page.getByText(/^This demo runs only in your browser, so there is no address that others could open/),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Copy address" })).toHaveCount(0);
  await expect(page.getByRole("list", { name: "Who cannot see all cards" })).toHaveCount(0);
  await expect(page.getByText(/^Plotgres could not find out who can see all cards/)).toHaveCount(0);
});

test("only one tab has the demo at a time", async ({ page, context }) => {
  await page.goto(demo);
  await expect(note(page)).toBeVisible();
  const other = await context.newPage();
  await other.goto(demo);
  await expect(other.getByText("The demo is open in another tab")).toBeVisible();
  await other.getByRole("button", { name: "Use it here" }).click();
  await expect(title(other, "Coffee and tea")).toBeVisible();
  await expect(page.getByText("The demo went on in another tab")).toBeVisible();
});

test("the shop comes back after a query that crashes PGlite", async ({ page }) => {
  await page.goto(demo);
  await openEditor(page);
  // It fills the stack. PGlite hides that, and answers as if there were no rows.
  await writeAndRun(page, "select repeat('[', 2000000)::json");
  await expect(page.getByText("The connection to the server was lost.").first()).toBeVisible();
  await writeAndRun(page, "select count(*) as products from products");
  await expect(page.getByRole("gridcell", { name: "12" })).toBeVisible();
});

test("leaving during the first start does not leave half an example", async ({ page, context }) => {
  // The log of the server says how far it is.
  for (const route of ["/api/setup", "/api/questions", "/api/dashboards"]) {
    const visit = await context.newPage();
    const reached = visit.waitForEvent("console", (message) => message.text().includes(route));
    await visit.goto(demo);
    // If the log arrives late, the example may be complete, and the next visits only open it.
    await Promise.race([reached, note(visit).waitFor()]);
    // A slow computer: the database has time to store what is there, while the server is busy.
    await visit
      .workers()
      .find((worker) => worker.url().includes("server.worker"))
      ?.evaluate(() => {
        const end = Date.now() + 1000;
        while (Date.now() < end);
      });
    await visit.close();
  }
  problems.length = 0; // Firefox and WebKit report what was still loading when somebody left.
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(chart(page, "Revenue by country")).toBeVisible();
  await goTo(page, "Questions");
  await expect(questions(page).getByRole("link", { name: "Orders of a customer" })).toBeVisible();
});

test("after a first visit that ended early, both databases are copies of one empty server", async ({
  page,
  context,
}) => {
  const visit = await context.newPage();
  const reached = visit.waitForEvent("console", (message) => message.text().includes("/api/setup"));
  await visit.goto(demo);
  await reached;
  await visit.close();
  problems.length = 0; // As above.
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  // Otherwise the worker that stays has made one itself, and keeps the memory for that.
  const origin = "SELECT system_identifier FROM pg_control_system()";
  expect(await runInPGlite(page, "plotgres", origin)).toBe(await runInPGlite(page, "shop", origin));
});

test("what an older version of the server stored is migrated", async ({ page }) => {
  await page.goto(demo);
  await openEditor(page);
  await writeAndRun(page, "select 1 as one");
  await save(page, "My SQL");

  // The same data, in the tables that there were before the last migration.
  const folder = join(import.meta.dirname, "../../internal/store/migrations");
  const migrations = readdirSync(folder).sort();
  const last = migrations.length;
  await runInPGlite(
    page,
    "plotgres",
    `
    ALTER SCHEMA plotgres RENAME TO newer;
    ${migrations
      .slice(0, -1)
      .map((name) => readFileSync(join(folder, name), "utf8"))
      .join("\n")}
    -- What only the last migration allows cannot be in the tables before it.
    DELETE FROM newer.cards WHERE question_id IN (SELECT question_id FROM newer.visualizations WHERE type = 'sunburst');
    DELETE FROM newer.questions WHERE id IN (SELECT question_id FROM newer.visualizations WHERE type = 'sunburst');
    SET LOCAL session_replication_role = replica; -- Foreign keys do not matter meanwhile.
    DO $copy$
    DECLARE
      command text;
    BEGIN
      FOR command IN
        SELECT format('DELETE FROM plotgres.%1$I; INSERT INTO plotgres.%1$I (%2$s) OVERRIDING SYSTEM VALUE SELECT %2$s FROM newer.%1$I',
          table_name, string_agg(quote_ident(column_name), ', '))
        FROM information_schema.columns AS older JOIN information_schema.columns AS newer USING (table_name, column_name)
        WHERE older.table_schema = 'plotgres' AND newer.table_schema = 'newer' AND older.is_generated = 'NEVER'
        GROUP BY table_name
      LOOP
        EXECUTE command;
      END LOOP;
    END
    $copy$;
    DELETE FROM plotgres.schema_migrations WHERE version = ${String(last)};
    DROP SCHEMA newer CASCADE;`,
  );
  // The answer to what may change something comes when everything is stored.
  await page.evaluate(async () => {
    await (await fetch("/api/nothing", { method: "POST" })).text();
  });

  const applied: string[] = [];
  page.on("console", (message) => {
    applied.push(...(/"migration applied","version":(\d+)/.exec(message.text())?.slice(1) ?? []));
  });
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(note(page)).toContainText("Your changes stay here.");
  await expect(chart(page, "Revenue by country")).toBeVisible();
  await goTo(page, "Questions");
  await expect(questions(page).getByRole("link", { name: "My SQL" })).toBeVisible();
  expect(applied).toEqual([String(last)]);
});

test("data of a demo with another shop or PostgreSQL is replaced, which the note says once", async ({ page }) => {
  await page.goto("/");
  const stores = () => page.evaluate(async () => (await indexedDB.databases()).map(({ name }) => name));
  await page.evaluate(async () => {
    // One that was used, and one of a visit that ended too early.
    for (const [name, files] of [
      ["/pglite/plotgres-demo-18-old", 1],
      ["/pglite/plotgres-demo-17-old", 0],
    ] as const) {
      await new Promise<void>((resolve, reject) => {
        const request = indexedDB.open(name, 21);
        request.onupgradeneeded = () => {
          const store = request.result.createObjectStore("FILE_DATA");
          for (let file = 0; file < files; file++) {
            store.put({ contents: new Uint8Array(1) }, `/${String(file)}`);
          }
        };
        request.onsuccess = () => {
          request.result.close();
          resolve();
        };
        request.onerror = () => {
          reject(new Error("no storage"));
        };
      });
    }
  });
  // A question of the old demo, which is not there any more.
  await page.goto(`${demo}questions/00000000-0000-4000-8000-000000000000`);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(note(page)).toContainText("Updated and started again.");
  await expect.poll(stores).toEqual([expect.stringMatching(/^\/pglite\/plotgres-demo-\d+-[\da-f]{12}$/)]);
  await page.reload();
  await expect(note(page)).toContainText("Your changes stay here.");
});

const inBoth = "Shop and support";

/** Runs a query through the API, as the app does it. The values are the texts of PostgreSQL. */
const run = (page: Page, path: string, body: object) =>
  page.evaluate(
    async ([address, content]) => {
      const answer = await fetch(address, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(content),
      });
      const lines = (await answer.text())
        .trim()
        .split("\n")
        .map((line) => JSON.parse(line) as unknown);
      const end = lines.at(-1) as { truncated?: boolean; error?: { code: string; message: string } };
      return {
        rows: lines.filter((line) => Array.isArray(line)) as (string | null)[][],
        truncated: end.truncated,
        error: end.error,
      };
    },
    [path, body] as const,
  );

/** The identifiers of questions or connections by their names. */
const idsOf = (page: Page, kind: "questions" | "connections") =>
  page.evaluate(async (name) => {
    const answer = (await (await fetch(`/api/${name}`)).json()) as Record<string, { id: string; name: string }[]>;
    return Object.fromEntries((answer[name] ?? []).map((item) => [item.name, item.id]));
  }, kind);

test("a second dashboard joins two databases, and says which table is from where", async ({ page }) => {
  await page.goto(demo);
  await openTab(page, "Delivery");
  await page.getByRole("main").getByRole("link", { name: inBoth }).click();
  await expect(title(page, inBoth)).toBeVisible();
  await expect(
    page.getByText(
      /support\.tickets is in the database Support, and customers, orders and products are in the database Shop/,
    ),
  ).toBeVisible();
  await expect(page.getByText(/An installation uses postgres_fdw/)).toBeVisible();
  const cards = [
    "Tickets by country and topic",
    "Damage tickets by product",
    "Repeat orders by support rating",
    "Late and damaged per 100 orders",
  ];
  for (const card of cards) {
    await expect(chart(page, card)).toBeVisible();
  }
  await page.getByRole("button", { name: "Country: No filter" }).click();
  await page.getByRole("dialog", { name: "Country" }).getByRole("option", { name: "Spain" }).click();
  await expect(page).toHaveURL(/\?country=Spain$/);
  await expect(
    page.getByRole("region", { name: cards[0] ?? "" }).getByRole("img", { name: /by Country, with 1 point/ }),
  ).toBeVisible();
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(chart(page, cards[3] ?? "")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.setViewportSize({ width: 1280, height: 720 });

  await test.step("the schema browser names the foreign server", async () => {
    await openEditor(page);
    await page.getByRole("treeitem", { name: "support", exact: true }).click();
    await page.getByRole("treeitem", { name: /^tickets/ }).click();
    const details = page.getByRole("complementary", { name: "Details" });
    await expect(details).toContainText("Read from the foreign server support");
    await expect(details).toContainText("An installation uses postgres_fdw.");
  });

  await test.step("a question without SQL suggests the table of the other database", async () => {
    await goTo(page, "Connections");
    await page.getByRole("link", { name: "New question on Shop" }).click();
    await page.getByRole("combobox", { name: "Search tables" }).fill("customers");
    await page.getByRole("option", { name: /^customers/ }).click();
    await page.getByRole("button", { name: "Add a table" }).click();
    await expect(page.getByText("Could belong together")).toBeVisible();
    await page
      .getByRole("option", { name: /^tickets/ })
      .first()
      .click();
    await expect(page.getByLabel("is the same as tickets")).toHaveValue("customer_id");
  });

  await test.step("both are connections of their own", async () => {
    await goTo(page, "Connections");
    await expect(page.getByRole("link", { name: "Combine databases" })).toHaveAttribute(
      "href",
      "https://plotgres.com/combine-databases/",
    );
    await page.getByRole("link", { name: "Write SQL on Support" }).click();
    await writeAndRun(
      page,
      "select current_user as who, max(opened_at) > now() - interval '2 days' as fresh from tickets",
    );
    await expect(page.getByRole("gridcell", { name: "support_reader" })).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "true" })).toBeVisible();
  });
});

test("the questions about both databases have the right numbers", async ({ page }) => {
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  const [questionIds, connections] = [await idsOf(page, "questions"), await idsOf(page, "connections")];
  const read = async (connection: string, sql: string) => {
    const { rows, truncated, error } = await run(page, `/api/connections/${connections[connection] ?? ""}/run`, {
      sql,
      parameters: [],
      values: {},
    });
    expect({ truncated, error }).toEqual({ truncated: false, error: undefined });
    return rows;
  };
  // Each table by itself, from its own database. Everything else is calculated here.
  const countries = new Map(
    (await read("Shop", "select id, country from customers")).map(([id, country]) => [id, country ?? ""]),
  );
  const orders = (
    await read(
      "Shop",
      "select id, customer_id, extract(epoch from ordered_at), to_char(ordered_at, 'YYYY-MM-01'), status from orders",
    )
  )
    .filter(([, , , , status]) => status !== "cancelled")
    .map(([id, customer, at, month]) => ({ id: id ?? null, customer, at: Number(at), month: month ?? "" }));
  const monthOf = new Map(orders.map(({ id, month }) => [id, month]));
  const firstMonth = (
    await read("Shop", "select to_char(date_trunc('month', now()) - interval '12 months', 'YYYY-MM-01')")
  )[0]?.[0];
  const products = new Map((await read("Shop", "select id, name from products")).map(([id, name]) => [id, name ?? ""]));
  const lines = (
    await Promise.all(
      [0, 1, 2].map((part) =>
        read("Shop", `select order_id, product_id from order_lines where order_id % 3 = ${String(part)}`),
      ),
    )
  ).flat();
  const tickets = (
    await read(
      "Support",
      `select customer_id, order_id, topic, rating, extract(epoch from closed_at),
    extract(epoch from closed_at + interval '90 days'), extract(epoch from now()) from tickets`,
    )
  ) // Not all days have 24 hours.
    .map(([customer, order, topic, rating, closed, until, now]) => ({
      customer,
      order: order ?? null,
      topic: topic ?? "",
      rating,
      closed: closed === null ? undefined : Number(closed),
      until: Number(until),
      now: Number(now),
    }));
  const count = (values: string[]) => {
    const counts = new Map<string, number>();
    for (const value of values) {
      counts.set(value, (counts.get(value) ?? 0) + 1);
    }
    return counts;
  };

  for (const country of [undefined, "Spain"]) {
    const answer = async (name: string) => {
      const { rows, error } = await run(page, `/api/questions/${questionIds[name] ?? ""}/run`, {
        values: country === undefined ? {} : { country },
      });
      expect(error).toBeUndefined();
      return rows;
    };
    const isHere = ({ customer }: { customer: string | null | undefined }) =>
      country === undefined || countries.get(customer ?? "") === country;
    const [here, ordersHere] = [tickets.filter(isHere), orders.filter(isHere)];

    const byTopic = await answer("Tickets by country and topic");
    expect(new Map(byTopic.map(([place, topic, number]) => [`${place ?? ""} ${topic ?? ""}`, Number(number)]))).toEqual(
      count(here.map(({ customer, topic }) => `${countries.get(customer ?? "") ?? ""} ${topic}`)),
    );

    const damaged = here.filter(({ topic }) => topic === "Damaged").map(({ order }) => order);
    const byProduct = await answer("Damage tickets by product");
    expect(new Map(byProduct.map(([name, number]) => [name, Number(number)]))).toEqual(
      count(
        lines
          .filter(([order]) => damaged.includes(order ?? ""))
          .map(([, product]) => products.get(product ?? "") ?? ""),
      ),
    );
    expect(byProduct[0]?.[0]).toBe("Glass teapot");

    const rated = here.flatMap(({ customer, rating, closed, until, now }) =>
      rating === null || rating === undefined || closed === undefined || until > now
        ? []
        : [
            {
              rating,
              returns: ordersHere.some(
                (order) => order.customer === customer && order.at > closed && order.at <= until,
              ),
            },
          ],
    );
    const ratings = [...new Set(rated.map(({ rating }) => rating))].sort();
    const shares = ratings.map((rating) => {
      const same = rated.filter((ticket) => ticket.rating === rating);
      return [
        rating,
        String(same.length),
        String(Math.round((100 * same.filter(({ returns }) => returns).length) / same.length)),
      ];
    });
    const again = await answer("Repeat orders by support rating");
    expect(again).toEqual(shares);

    const months = [...new Set(ordersHere.map(({ month }) => month))]
      .filter((month) => month >= (firstMonth ?? ""))
      .sort();
    const per100 = (month: string, topic: string) =>
      (100 * here.filter((ticket) => ticket.topic === topic && monthOf.get(ticket.order) === month).length) /
      ordersHere.filter((order) => order.month === month).length;
    const perMonth = await answer("Late and damaged per 100 orders");
    expect(perMonth.map(([month]) => month)).toEqual(months);
    for (const [month, late, broken] of perMonth) {
      expect(Math.abs(Number(late) - per100(month ?? "", "Late delivery"))).toBeLessThan(0.051);
      expect(Math.abs(Number(broken) - per100(month ?? "", "Damaged"))).toBeLessThan(0.051);
    }

    if (country === undefined) {
      // What the example wants to show.
      const late = byTopic.filter(([, topic]) => topic === "Late delivery").sort((a, b) => Number(b[2]) - Number(a[2]));
      expect(late[0]?.[0]).toBe("Spain");
      expect(Number(again.at(-1)?.[2])).toBeGreaterThan(Number(again[0]?.[2]) + 20);
    }
  }
});

test("the two databases neither wait for each other nor hide what goes wrong", async ({ page }) => {
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  const { Shop: shop = "", Support: support = "" } = await idsOf(page, "connections");
  const query = (connection: string, sql: string) =>
    run(page, `/api/connections/${connection}/run`, { sql, parameters: [], values: {} });
  const joined = "select count(*) from support.tickets join orders on orders.id = order_id";
  const answers = await Promise.all(
    Array.from({ length: 12 }, (_, index) =>
      query(index % 2 === 0 ? shop : support, index % 2 === 0 ? joined : "select count(order_id) from tickets"),
    ),
  );
  expect(answers.map(({ error }) => error)).toEqual(answers.map(() => undefined));
  expect(new Set(answers.map(({ rows }) => rows[0]?.[0])).size).toBe(1);

  // Only one of them works at a time. Whoever waits too long for the other learns why.
  const slow = query(shop, "select count(*) from support.tickets, generate_series(1, 5000000000)");
  await expect
    .poll(async () => (await query(support, "select count(*) from tickets")).error?.code)
    .toBe("data_server_too_many_connections");
  expect((await slow).error?.code).toBe("query_timed_out");
  expect((await query(support, "select count(order_id) from tickets")).rows).toEqual(answers[0]?.rows);

  // Nobody can change the support, but if its table were not there, this is what people would see.
  await runInPGlite(page, "support", "SET SESSION AUTHORIZATION postgres; ALTER TABLE tickets RENAME TO moved");
  await openEditor(page);
  await writeAndRun(page, joined);
  await expect(
    page.getByText("A table of the other database is not there any more, or it changed since it was imported.").first(),
  ).toBeVisible();

  // Stopping a query makes both again.
  await writeAndRun(page, "select count(*) from support.tickets, generate_series(1, 5000000000)");
  await cancelWhatRuns(page);
  await expect(page.getByText(/^Cancelled after/)).toBeVisible();
  expect((await query(shop, joined)).rows).toEqual(answers[0]?.rows);
  expect((await query(support, "select count(order_id) from tickets")).rows).toEqual(answers[0]?.rows);
});

test("without memory for the support, the shop works, and only its questions fail", async ({ page, baseURL }) => {
  await page.context().addCookies([{ name: "memory", value: "little", url: baseURL ?? "" }]);
  let made = 0;
  page.on("worker", (worker) => {
    made += worker.url().includes("database.worker") ? 1 : 0;
  });
  await page.goto(demo);
  await expect(chart(page, "Revenue by country")).toBeVisible();
  const before = made;
  const { Shop: shop = "", Support: support = "" } = await idsOf(page, "connections");
  const query = (connection: string, sql: string) =>
    run(page, `/api/connections/${connection}/run`, { sql, parameters: [], values: {} });
  expect((await query(support, "select count(*) from tickets")).error?.code).toBe("data_server_no_database");
  expect((await query(shop, "select count(*) from products")).rows).toEqual([["12"]]);
  await goTo(page, "Dashboards");
  await page.getByRole("main").getByRole("table").getByRole("link", { name: inBoth }).click();
  await expect(
    page
      .getByRole("region", { name: "Repeat orders by support rating" })
      .getByText("The database server cannot reach the other database."),
  ).toBeVisible();
  expect(made).toBe(before);
});

test("somebody who comes back learns that the databases cannot be made", async ({ page }) => {
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await page.route(/\/file_fdw[^/]*\.gz$/, (route) => route.fulfill({ status: 404 }));
  await page.goto(demo);
  await expect(page.getByText("The demo does not work here")).toBeVisible();
  await expect(page.getByText(/file_fdw/)).toBeVisible();
  problems = problems.filter((problem) => !problem.includes("file_fdw"));
});

test.describe("after an update of the website", () => {
  // The files that are missing, which this is about.
  const isExpected = (problem: string) =>
    /could not be loaded|Failed to (?:fetch|load)|error loading|Importing a module script failed|MIME type|Loading module|Unable to preload|Load failed|^Error$|React error #520/i.test(
      problem,
    );
  test.afterEach(() => {
    problems = problems.filter((problem) => !isExpected(problem));
  });

  /** The page of the old demo is still in the browser, and its files are not on the website any more. */
  async function openOldPage(page: Page, build: string) {
    const url = new URL(demo, test.info().project.use.baseURL).origin;
    await page.context().addCookies([{ name: "build", value: build, url }]);
    // The files of the app that are on their way.
    const files = new Set<Request>();
    page.on("request", (request) => {
      if (request.url().includes("/demo/assets/")) {
        files.add(request);
      }
    });
    page.on("requestfinished", (request) => {
      files.delete(request);
    });
    page.on("requestfailed", (request) => {
      files.delete(request);
    });
    await page.goto(demo);
    await expect(title(page, "Coffee and tea")).toBeVisible();
    // The charts and the table have files of their own. If one is still missing at the update, the page renews
    // itself at once, and not when the test does something.
    for (const card of charts) {
      await expect(chart(page, card)).toBeVisible();
    }
    await expect(page.getByRole("region", { name: "Best sellers" }).getByRole("gridcell").first()).toBeVisible();
    await expect.poll(() => files.size).toBe(0);
    return () => page.context().clearCookies({ name: "build" });
  }
  const isOld = (page: Page) =>
    page.evaluate(() => document.querySelector("script[type=module]")?.getAttribute("src")?.includes("/old-") === true);

  for (const [build, missing] of [
    ["old", "its script is"],
    ["old-scripts", "only the larger files are"],
  ] as const) {
    test(`it loads the new page once if ${missing} missing`, async ({ page }) => {
      const update = await openOldPage(page, build);
      await openEditor(page);
      await writeAndRun(page, "select 1 as one");
      await save(page, "My SQL");
      await update();
      const pages: string[] = [];
      page.on("framenavigated", (frame) => {
        pages.push(frame.url());
      });
      await page.goto(demo);
      await expect(title(page, "Coffee and tea")).toBeVisible();
      expect(await isOld(page)).toBe(false);
      expect(pages.filter((url) => url.includes("demo-renewed="))).toHaveLength(1);
      await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}$/);
      await expect(note(page)).toContainText("Your changes stay here.");
      await goTo(page, "Questions");
      await expect(questions(page).getByRole("link", { name: "My SQL" })).toBeVisible();
    });
  }

  test("it loads the new page when a part of the app is missing later, and stays at the same place", async ({
    page,
  }) => {
    const update = await openOldPage(page, "old");
    await update();
    await goTo(page, "Library");
    await expect.poll(() => isOld(page).catch(() => true)).toBe(false);
    await expect(title(page, "Library")).toBeVisible();
    await expect(page).toHaveURL(/\/demo\/library$/);
  });

  test("it does so again after the next update, but not at once", async ({ page }) => {
    await page.addInitScript(() => {
      const now = performance.now.bind(performance);
      const passed = window as unknown as { passed?: number };
      performance.now = () => now() + (passed.passed ?? 0);
    });
    const update = await openOldPage(page, "old");
    await update();
    await goTo(page, "Library");
    await expect.poll(() => isOld(page).catch(() => true)).toBe(false);
    await expect(title(page, "Library")).toBeVisible();
    // The other build is the newer one now.
    await page.context().addCookies([{ name: "build", value: "old", url: new URL(page.url()).origin }]);
    const renews = () =>
      page.evaluate(async () => (window as unknown as { renewDemo: () => Promise<boolean> }).renewDemo());
    expect(await renews()).toBe(false);
    await page.evaluate(() => {
      (window as unknown as { passed: number }).passed = 600_000;
    });
    await goTo(page, "Alerts");
    await expect.poll(() => isOld(page).catch(() => false)).toBe(true);
    await expect(title(page, "Alerts")).toBeVisible();
  });

  test("somebody who stays because of unsaved work is asked again at the next failure", async ({ page }) => {
    const update = await openOldPage(page, "old-scripts");
    await page.getByRole("link", { name: "Edit" }).click();
    await page.getByRole("button", { name: "Add text" }).click();
    const text = page.getByRole("dialog", { name: "Add text" });
    await text.getByRole("textbox").last().fill("Not saved");
    await text.getByRole("button", { name: "Add text" }).click();
    await update();
    let asked = 0;
    page.on("dialog", (dialog) => {
      asked++;
      void (asked === 1 ? dialog.dismiss() : dialog.accept());
    });
    const miss = () =>
      page.evaluate(() => {
        window.dispatchEvent(new Event("vite:preloadError"));
      });
    await miss();
    await expect.poll(() => asked).toBe(1);
    await expect(page.getByText("Not saved")).toBeVisible();
    await miss();
    await expect.poll(() => isOld(page).catch(() => true)).toBe(false);
    expect(asked).toBe(2);
  });

  test("a filter that is called open stays in the address", async ({ page }) => {
    const update = await openOldPage(page, "old");
    const address = await page.evaluate(() => {
      history.replaceState(null, "", "?open=Italy&renewed=yes");
      return window.location.pathname + window.location.search;
    });
    await update();
    await page.reload(); // By 404.html, as the address of a page in the demo.
    await expect(title(page, "Coffee and tea")).toBeVisible();
    await page.context().addCookies([{ name: "build", value: "old", url: new URL(page.url()).origin }]);
    const isRenewing = page.waitForURL(/demo-renewed=/, { waitUntil: "commit" });
    const seen = page.waitForRequest((request) => request.url().includes("demo-renewed="));
    await page.evaluate(() => {
      void (window as unknown as { renewDemo: () => Promise<boolean> }).renewDemo();
    });
    await isRenewing.catch(() => undefined);
    expect(new URL((await seen).url()).searchParams.get("demo-open")).toBe(address.slice(demo.length));
    await expect(title(page, "Coffee and tea")).toBeVisible();
  });

  test("it loads the new page when the shop cannot start again", async ({ page }) => {
    const update = await openOldPage(page, "old");
    await openEditor(page);
    await writeAndRun(page, "select 1 as one");
    await expect(page.getByText(/^1 row in/)).toBeVisible();
    await update();
    await writeAndRun(page, "select count(*) from generate_series(1, 5000000000)");
    await cancelWhatRuns(page);
    await expect.poll(() => isOld(page).catch(() => true)).toBe(false);
    await expect(note(page)).toBeVisible();
    await writeAndRun(page, "select count(*) as products from products");
    await expect(page.getByRole("gridcell", { name: "12" })).toBeVisible();
  });

  test("it says that it does not work if the new page misses files too", async ({ page }) => {
    await page.route(/\/server-[^/]*\.gz$/, (route) => route.fulfill({ status: 404 }));
    let loads = 0;
    page.on("domcontentloaded", () => {
      loads++;
    });
    await page.goto(demo);
    await expect(page.getByText("The demo does not work here")).toBeVisible();
    await expect(page.getByText(/server could not be loaded: 404/)).toBeVisible();
    expect(loads).toBe(1); // The website has no other page.

    // And if it has, but that one does not work either.
    await page.route(/\/demo\/$/, async (route) => {
      await (route.request().resourceType() === "document"
        ? route.fallback()
        : route.fulfill({ body: "<script type=module src=new.js></script>" }));
    });
    await page.reload();
    await expect(page.getByText(/server could not be loaded: 404/)).toBeVisible();
    expect(loads).toBe(3);
    await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
  });
});

for (const encoding of [undefined, "gzip"]) {
  test(`it starts when the server ${encoding === undefined ? "does not name" : "names"} gzip as the encoding of files`, async ({
    page,
    context,
    baseURL,
  }) => {
    await context.addCookies([{ name: "encoding", value: encoding ?? "none", url: baseURL ?? "" }]);
    const file = page.waitForResponse(/\/server-[^/]*\.gz$/);
    await page.goto(demo);
    expect((await file).headers()["content-encoding"]).toBe(encoding);
    await expect(title(page, "Coffee and tea")).toBeVisible();
  });
}

test("it works in a browser that blocks storage", async ({ page }) => {
  // As Chrome does it if somebody blocks all cookies.
  await page.addInitScript(() => {
    const blocked = () => {
      throw new DOMException("Access is denied for this document.", "SecurityError");
    };
    for (const name of ["localStorage", "sessionStorage", "indexedDB"]) {
      Object.defineProperty(window, name, { get: blocked });
    }
    navigator.locks.request = () => Promise.reject(new DOMException("Access is denied.", "SecurityError"));
  });
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(note(page)).toContainText("Your changes are gone when you close it.");
  await note(page).getByRole("button", { name: "Start again" }).click();
  const again = page.waitForEvent("load");
  await page.getByRole("dialog", { name: "Start again?" }).getByRole("button", { name: "Start again" }).click();
  await again;
  await expect(title(page, "Coffee and tea")).toBeVisible();
});

test("each person sees their own rows", async ({ page }) => {
  await page.goto(demo);
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await goTo(page, "Dashboards");
  await page.getByRole("table", { name: "Dashboards" }).getByRole("link", { name: "My visits" }).click();
  const visits = page.getByRole("region", { name: "My next visits", exact: true });
  await expect(visits.getByText("Casa del Té")).toBeVisible();

  const seeAs = async (name: string, own: string) => {
    await page.getByRole("button", { name: "Account: Visitor" }).click();
    await page.getByRole("menuitem", { name: `See as ${name}` }).click();
    const bar = page.getByRole("region", { name: "Viewing as someone else" });
    await expect(bar).toContainText(`You see Plotgres as ${name}, viewer.`);
    await page.getByRole("link", { name: "My visits" }).first().click();
    await expect(visits.getByText(own)).toBeVisible();
    await expect(visits.getByText("Casa del Té")).toBeHidden();
    await bar.getByRole("button", { name: "Exit preview" }).click();
    await expect(bar).toBeHidden();
  };
  await seeAs("Lena Brandt", "Rösterei am Hafen");
  await seeAs("Marco Rossi", "Torrefazione Bassi");
  // The visitor is an editor again, and not the administrator who looked for them.
  await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Users" })).toBeHidden();
  await expect(page.getByRole("button", { name: "Create" })).toBeVisible();
});

/** The steps in the text of the first dashboard. What it says about Italy is true on any day, see web/demo/src/shop.test.ts. */
for (const input of ["mouse", "finger", "keyboard"] as const) {
  test.describe(`with ${input === "keyboard" ? "the" : "a"} ${input}`, () => {
    test.use(
      input === "finger"
        ? { viewport: { width: 390, height: 844 }, hasTouch: true }
        : { viewport: { width: 1440, height: 900 } },
    );

    test("the walkthrough leads to what changed, to one country and to the rows of another person", async ({
      page,
    }) => {
      const press = async (target: Locator) => {
        if (input === "keyboard") {
          await target.focus();
          await page.keyboard.press("Enter");
        } else {
          await (input === "finger" ? target.tap() : target.click());
        }
      };
      /** With the keyboard, the arrow keys lead to an item from the first one, which gets the focus once the menu is open. */
      const choose = async (list: Locator, name: string) => {
        const item = list.getByRole("menuitem", { name });
        await expect(item).toBeVisible();
        if (input === "keyboard") {
          await expect(list.getByRole("menuitem").or(list.getByRole("menuitemradio")).first()).toBeFocused();
          await expect(async () => {
            await page.keyboard.press("ArrowDown");
            await expect(item).toBeFocused({ timeout: 100 });
          }).toPass({ intervals: [0] });
        }
        await press(item);
      };
      await page.goto(demo);
      const steps = page.getByRole("main").getByRole("listitem");
      await expect(
        steps.filter({
          hasText: "In Revenue by month, click last month, then What changed? Of all countries, Italy grew the most.",
        }),
      ).toBeVisible();
      const drawing = chart(page, "Revenue by month");
      await expect(drawing).toBeVisible();
      if (input === "mouse") {
        for (const card of ["Revenue last month", "Revenue by month", "Revenue by country"]) {
          await expect(page.getByRole("region", { name: card, exact: true })).toBeInViewport({ ratio: 0.9 });
        }
      }

      const lastMonth = await page.evaluate(() => {
        const now = new Date();
        return new Date(now.getFullYear(), now.getMonth() - 1).toLocaleDateString("en-US", {
          month: "short",
          year: "numeric",
        });
      });
      const menu = page.getByRole("menu", { name: /^Drill down into/ });
      await drawing.scrollIntoViewIfNeeded();
      if (input === "keyboard") {
        await page.getByRole("region", { name: "Revenue by month", exact: true }).getByRole("application").focus();
        await page.keyboard.press("ArrowRight");
        await page.keyboard.press("End");
        await page.keyboard.press("Enter");
        // On the first day of a month there may be no order of this month yet.
        if ((await menu.getAttribute("aria-label")) !== `Drill down into ${lastMonth}`) {
          await page.keyboard.press("Escape");
          await page.keyboard.press("ArrowLeft");
          await page.keyboard.press("Enter");
        }
      } else {
        // From the right, until it is the bar of last month.
        const { width, height } = await drawing.evaluate((element) => element.getBoundingClientRect());
        for (let x = width - 12; x > width / 2; x -= 6) {
          const position = { x, y: height * 0.6 };
          await (input === "finger" ? drawing.tap({ position }) : drawing.click({ position }));
          const name = await menu.getAttribute("aria-label", { timeout: 1000 }).catch(() => null);
          if (name === `Drill down into ${lastMonth}`) {
            break;
          }
          if (name !== null) {
            await page.keyboard.press("Escape");
            await expect(menu).toBeHidden();
          }
        }
      }
      await expect(menu).toHaveAttribute("aria-label", `Drill down into ${lastMonth}`);
      await choose(menu, "What changed?");
      const changed = page.getByRole("dialog", { name: `What changed in ${lastMonth}?` });
      await expect(changed.getByRole("tab", { name: "By country", selected: true })).toBeVisible();
      await expect(
        changed.getByText(/^(?:The largest part is|Two parts go against each other:) Italy: \+€/).first(),
      ).toBeVisible();
      await press(changed.getByRole("button", { name: "Close" }).last());

      await expect(chart(page, "Orders by channel")).toBeVisible();
      await press(
        page.getByRole("region", { name: "Revenue by country", exact: true }).getByRole("button", { name: /^Italy/ }),
      );
      await expect(page).toHaveURL(/[?&]country=Italy\b/);
      await expect(page.getByRole("button", { name: "Country: Italy" })).toBeVisible();
      await expect(page.getByRole("region", { name: "Revenue last month" }).getByText(/^▲ \+€/)).toBeVisible();

      await press(page.getByRole("main").getByRole("link", { name: "My visits", exact: true }));
      await expect(title(page, "My visits")).toBeVisible();
      const visits = page.getByRole("region", { name: "My next visits", exact: true });
      await expect(visits.getByText("Casa del Té")).toBeVisible();
      await press(page.getByRole("button", { name: input === "finger" ? "More" : "Account: Visitor", exact: true }));
      await choose(page.getByRole("menu").filter({ hasText: "See as" }), "See as Lena Brandt");
      await expect(page.getByRole("region", { name: "Viewing as someone else" })).toBeVisible();
      await press(page.getByRole("main").getByRole("link", { name: "My visits" }).first());
      await expect(visits.getByText("Rösterei am Hafen")).toBeVisible();
    });
  });
}

test("the note fits on a small phone, and starting again asks first", async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 700 });
  await page.goto(demo);
  await expect(note(page)).toContainText("Your changes stay here.");
  expect(await note(page).evaluate((element) => element.scrollWidth)).toBeLessThanOrEqual(320);
  const text = note(page).getByRole("paragraph");
  expect(
    await text.evaluate(
      (element) => element.scrollWidth > element.clientWidth || element.scrollHeight > element.clientHeight,
    ),
  ).toBe(false);
  await expect(note(page).getByRole("link", { name: /^Install/ })).toHaveAttribute(
    "href",
    "https://plotgres.com/#install",
  );
  const again = note(page).getByRole("button", { name: "Start again" });
  expect(await again.evaluate((element) => element.getBoundingClientRect().height)).toBeGreaterThanOrEqual(44);
  await again.click();
  await expect(
    page.getByRole("dialog", { name: "Start again?" }).getByRole("button", { name: "Cancel" }),
  ).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("dialog", { name: "Start again?" })).toBeHidden();
  await expect(title(page, "Coffee and tea")).toBeVisible();
});

test("the shop keeps the months of its connection when somebody comes back from another time zone", async ({
  page,
}) => {
  await page.addInitScript(() => {
    const own = Intl.DateTimeFormat;
    const zone = new URLSearchParams(window.location.search).get("zone");
    if (zone !== null) {
      // Only a format without a zone of its own asks for that of the browser.
      Intl.DateTimeFormat = new Proxy(own, {
        apply: (_, __, [locales, options]: [string?, Intl.DateTimeFormatOptions?]) =>
          own(locales, { timeZone: zone, ...options }),
      });
    }
  });
  // The shop gets it from the page with the message that starts everything, and shop.test.ts checks what it does with it.
  await page.addInitScript(() => {
    const post = Reflect.get(Worker.prototype, "postMessage") as (this: Worker, ...message: unknown[]) => void;
    Worker.prototype.postMessage = function (this: Worker, ...message: unknown[]) {
      const [data] = message as [{ type?: string; timeZone?: string }];
      if (data.type === "start") {
        document.documentElement.dataset.sentZone = data.timeZone;
      }
      post.apply(this, message);
    };
  });
  for (const zone of ["Pacific/Kiritimati", "Pacific/Pago_Pago"]) {
    await page.goto(`${demo}?zone=${zone}`);
    await expect(title(page, "Coffee and tea")).toBeVisible();
    const { Shop: shop = "" } = await idsOf(page, "connections");
    const { rows } = await run(page, `/api/connections/${shop}/run`, {
      sql: "select current_setting('TimeZone')",
      parameters: [],
      values: {},
    });
    expect(rows).toEqual([["Pacific/Kiritimati"]]);
    expect(await page.evaluate(() => document.documentElement.dataset.sentZone)).toBe("Pacific/Kiritimati");
  }
});
