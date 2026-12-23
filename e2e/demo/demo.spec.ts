import { type BrowserContext, expect, type Page, test } from "@playwright/test";

const demo = "/plotgres/demo/";
const note = (page: Page) => page.getByRole("complementary", { name: "About this demo" });
const chart = (page: Page, card: string) => page.getByRole("region", { name: card, exact: true })
  .getByRole("img").or(page.getByRole("region", { name: card, exact: true }).getByRole("list", { name: /^Bar chart/ }));
const title = (page: Page, name: string) => page.getByRole("heading", { name, exact: true, level: 1 });
/** Not the tab of the same name, nor what the list beside the page has. */
const goTo = (page: Page, name: string) => page.getByRole("navigation", { name: "Main" }).getByRole("link", { name }).click();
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
    await page.getByRole("button", { name: "Apply" }).click();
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
    await page.getByRole("dialog").getByRole("button", { name: "My products" }).click();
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
  await expect(page.getByRole("link", { name: "Orders to send" })).toBeVisible();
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
  await expect(page.getByRole("link", { name: "Orders of a customer" })).toBeVisible();
});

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
