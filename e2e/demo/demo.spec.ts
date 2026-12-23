import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { type BrowserContext, expect, type Page, test } from "@playwright/test";

const demo = "/plotgres/demo/";
const note = (page: Page) => page.getByRole("complementary", { name: "About this demo" });
const chart = (page: Page, card: string) => page.getByRole("region", { name: card, exact: true })
  .getByRole("img").or(page.getByRole("region", { name: card, exact: true }).getByRole("list", { name: /^Bar chart/ }));
const title = (page: Page, name: string) => page.getByRole("heading", { name, exact: true, level: 1 });
/** Not the tab of the same name, nor what the list beside the page has. */
const goTo = (page: Page, name: string) => page.getByRole("navigation", { name: "Main" }).getByRole("link", { name }).click();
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
  await context.exposeFunction("reportPolicyViolation", (violation: string) => { problems.push(violation); });
  await context.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (event) => {
      (window as unknown as { reportPolicyViolation: (text: string) => void })
        .reportPolicyViolation(`${event.violatedDirective} blocked ${event.blockedURI}`);
    });
  });
  return problems;
}

let problems: string[];
test.beforeEach(async ({ context, baseURL }) => { problems = await watch(context, baseURL); });
test.afterEach(() => { expect(problems).toEqual([]); });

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

async function save(page: Page, name: string) {
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("textbox", { name: "Name" }).fill(name);
  await page.getByRole("button", { name: "Save question" }).click();
  await expect(page).toHaveURL(/\/demo\/questions\/[\da-f-]{36}$/);
}

type Execute = (index: number, message: Uint8Array, onData: (bytes: Uint8Array) => void) => Promise<void>;

/**
 * Runs SQL as a superuser in the data of Plotgres or in the shop, and returns the answer as text.
 * The server asks each database one thing after the other. This comes in between when it asks
 * nothing, and lets it wait meanwhile. Otherwise one would get the answer of the other.
 */
async function runInPGlite(page: Page, database: "plotgres" | "shop", sql: string): Promise<string> {
  const worker = page.workers().find((candidate) => candidate.url().includes("server.worker"));
  const answer = await worker?.evaluate(async ([index, text]) => {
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
      ownAnswer = execute(index, query, (bytes) => { received += new TextDecoder().decode(bytes); });
      await ownAnswer;
    } finally {
      plotgresDemo.execute = execute;
    }
    return received;
  }, [database === "plotgres" ? 0 : 1, sql] as const);
  if (answer === undefined || answer.includes("SERROR")) {
    throw new Error(`PGlite answered: ${String(answer)}`);
  }
  return answer;
}

test("somebody tries it, comes back, and starts again", async ({ page }) => {
  await page.goto("/plotgres/");
  await page.getByRole("link", { name: "Try it in your browser" }).click();
  await expect(title(page, "Coffee and tea")).toBeVisible();
  await expect(note(page)).toContainText("Your changes stay here.");
  // Two are SQL, and two come from the query builder.
  for (const card of ["Revenue per month by category", "Orders per day", "Revenue by country", "New customers per month"]) {
    await expect(chart(page, card)).toBeVisible();
  }

  await test.step("filter the dashboard", async () => {
    await page.getByRole("textbox", { name: "Country" }).fill("Italy");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL(/\?country=Italy$/);
    const toSend = page.getByRole("region", { name: "Orders to send" });
    await expect(toSend.getByRole("gridcell", { name: "Italy" }).first()).toBeVisible();
    await expect(toSend.getByRole("gridcell", { name: "Germany" })).toHaveCount(0);
  });

  await test.step("write SQL", async () => {
    await goTo(page, "Connections");
    await expect(page.getByText("it cannot connect to other databases")).toBeVisible();
    await page.getByRole("link", { name: "Write SQL on Shop" }).click();
    // The data ends today.
    await writeAndRun(page, "select current_user as who, max(ordered_at) > now() - interval '1 day' as fresh from orders");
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
    await page.getByRole("button", { name: "Save" }).click();
    await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}$/);
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
  });

  // The address of the dashboard is inside the demo, so 404.html has to lead back to it.
  await page.reload();
  await expect(page.getByRole("region", { name: "My products" }).getByRole("gridcell", { name: "House blend" })).toBeVisible();
  await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}$/);

  // The browser does not ask about unsaved changes, because everything is deleted anyway.
  await page.getByRole("link", { name: "Edit" }).click();
  await page.getByRole("button", { name: "Add text" }).click();
  const text = page.getByRole("dialog", { name: "Add text" });
  await text.getByRole("textbox").last().fill("Not saved");
  await text.getByRole("button", { name: "Add text" }).click();
  page.on("dialog", (dialog) => { problems.push(`the browser asked: ${dialog.type()}`); void dialog.dismiss(); });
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
  await page.getByRole("button", { name: "Cancel" }).click();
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
      const answer = await fetch(path, body === undefined ? {} : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
      const text = await answer.text();
      if (!answer.ok) {
        throw new Error(`${path}: ${text}`);
      }
      return JSON.parse(text) as { id: string; connections: { id: string }[] };
    };
    const connection = (await send("/api/connections")).connections[0]?.id;
    const parameter = (name: string, type: string, more: object = {}) => ({ name, label: "", type, default_value: null, required: false, ...more });
    const question = await send("/api/questions", {
      connection_id: connection, name: "Customers who ordered", description: "", kind: "sql", visualization: { type: "table" },
      sql: `select c.country, c.name from customers c where true [[ and c.country = any({{countries}}) ]] [[ and c.id::text = {{customer}} ]]
        [[ and exists (select from orders o where o.customer_id = c.id and o.ordered_at >= {{when.start}} and o.ordered_at < {{when.end}}) ]] order by 1, 2`,
      parameters: [parameter("countries", "text", { multiple: true }), parameter("customer", "text"), parameter("when", "period")],
    });
    const column = (value_column: string, more: object = {}) => ({ from: "column", only: true, connection_id: connection, schema: "public", table: "customers", value_column, ...more });
    const filter = (name: string, label: string, type: string, more: object) => ({ name, label, type, default_value: null, ...more });
    return (await send("/api/dashboards", {
      name: "Customers", description: "",
      cards: [{ kind: "question", question_id: question.id, x: 0, y: 0, width: 12, height: 6, mappings: ["countries", "customer", "when"].map((name) => ({ parameter: name, filter: name })) }],
      filters: [
        filter("countries", "Countries", "text", { multiple: true, choices: column("country") }),
        filter("customer", "Customer", "text", { choices: column("id", { depends_on: [{ on: "countries", target: "country" }] }) }),
        filter("when", "Ordered", "period", { default_value: "last-2-years-including-current" }),
      ],
    })).id;
  });
  await page.goto(`${demo}dashboards/${id}`);
  const cells = (name: string) => page.getByRole("region", { name: "Customers who ordered" }).getByRole("gridcell", { name, exact: true });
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
  await filters.getByRole("button", { name: "Customer: No value" }).click();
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
  await page.getByRole("link", { name: "Revenue by country" }).first().click();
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
  await page.getByRole("link", { name: "Revenue by country" }).first().click();
  await expect(schedule).toContainText(/From \d\d:\d\d today/);
  await expect(drawing).toBeVisible();

  await page.getByRole("button", { name: "Account: Visitor" }).click();
  await expect(page.getByRole("menuitem", { name: "Sign out" })).toHaveCount(0);
  await page.getByRole("menuitem", { name: "Your account" }).click();
  await expect(title(page, "Your account")).toBeVisible();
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
  await expect(page.getByText("The demo is only in your browser, so nobody else could open a link to it.")).toBeVisible();
  await expect(page.getByRole("list", { name: "Who does not see all cards" })).toHaveCount(0);
  await expect(page.getByText(/^Who sees all cards is not known/)).toHaveCount(0);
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
    await visit.workers().find((worker) => worker.url().includes("server.worker"))?.evaluate(() => {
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

test("after a first visit that ended early, both databases are copies of one empty server", async ({ page, context }) => {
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
  await runInPGlite(page, "plotgres", `
    ALTER SCHEMA plotgres RENAME TO newer;
    ${migrations.slice(0, -1).map((name) => readFileSync(join(folder, name), "utf8")).join("\n")}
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
    DROP SCHEMA newer CASCADE;`);
  // The answer to what may change something comes when everything is stored.
  await page.evaluate(async () => { await (await fetch("/api/nothing", { method: "POST" })).text(); });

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
  await page.goto("/plotgres/");
  const stores = () => page.evaluate(async () => (await indexedDB.databases()).map(({ name }) => name));
  await page.evaluate(async () => {
    // One that was used, and one of a visit that ended too early.
    for (const [name, files] of [["/pglite/plotgres-demo-18-old", 1], ["/pglite/plotgres-demo-17-old", 0]] as const) {
      await new Promise<void>((resolve, reject) => {
        const request = indexedDB.open(name, 21);
        request.onupgradeneeded = () => {
          const store = request.result.createObjectStore("FILE_DATA");
          for (let file = 0; file < files; file++) {
            store.put({ contents: new Uint8Array(1) }, `/${String(file)}`);
          }
        };
        request.onsuccess = () => { request.result.close(); resolve(); };
        request.onerror = () => { reject(new Error("no storage")); };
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

for (const encoding of [undefined, "gzip"]) {
  test(`it starts when the server ${encoding === undefined ? "does not name" : "names"} gzip as the encoding of files`, async ({ page, context, baseURL }) => {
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
    const blocked = () => { throw new DOMException("Access is denied for this document.", "SecurityError"); };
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
