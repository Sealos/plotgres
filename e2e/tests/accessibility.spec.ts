import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { metadata } from "../environment.ts";
import { expect, signIn, test } from "../fixtures.ts";
import { chart, type Library, listed, unique } from "../library.ts";
import { connect } from "../sample.ts";

// The setup is in first-run.ts, and the page for visitors in sharing.spec.ts.

const heading = (page: Page, name: string) => async () => {
  await expect(page.getByRole("heading", { name, level: 1 })).toBeVisible();
};

test("the sign-in can be used by everyone", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  await page.goto("/");
  await expectAccessible(page, heading(page, "Sign in"));
});

async function sales(library: Library) {
  const connection = await library.connection({ default_access: "sql" });
  const months = await library.question(
    connection,
    "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12",
    { name: unique("Revenue by month"), ...chart("line", "month", "revenue") },
  );
  const countries = await library.question(
    connection,
    "select country, count(*) as customers from customers where country = coalesce({{country}}, country) group by 1 order by 2 desc, 1",
    {
      name: unique("Customers by country"),
      ...chart("bar", "country", "customers"),
      parameters: [{ name: "country", label: "Country", type: "text", default_value: null, required: false }],
    },
  );
  const products = await library.question(connection, "select id, name, price from products order by id limit 20", {
    name: unique("Products"),
  });
  const total = await library.question(connection, "select count(*) as orders from orders", { name: unique("Orders") });
  const dashboard = await library.dashboard(
    [
      { question: months, title: "Revenue" },
      { question: countries, title: "Customers", x: 6, mappings: [{ parameter: "country", filter: "country" }] },
      { question: products, title: "Products", y: 4 },
      { question: total, title: "Orders", x: 6, y: 4 },
      { body: "Only paid orders count.", title: "About these numbers", y: 8 },
    ],
    { name: unique("Sales"), filters: [{ name: "country", label: "Country", type: "text", default_value: null }] },
  );
  return { connection, countries, dashboard };
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("dashboards can be used by everyone", async ({ page, library }) => {
    const { dashboard } = await sales(library);
    const complete = async () => {
      await expect(
        page
          .getByRole("img", { name: /^Line chart/ })
          .or(page.getByRole("list", { name: /^Bar chart/ }))
          .first(),
      ).toBeVisible();
      await expect(page.getByRole("grid")).toBeVisible();
      await expect(page.getByText("Loading")).toHaveCount(0);
    };
    await page.goto(`/dashboards/${dashboard.id}`);
    await expectAccessible(page, complete);
    // With what a filter leaves out, on the cards and in its list.
    await page.goto(`/dashboards/${dashboard.id}?country=IT`);
    await expectAccessible(page, async () => {
      await complete();
      await expect(page.getByRole("region", { name: "Products" }).getByText("Not filtered by Country")).toBeVisible();
      const reach = page.getByRole("button", { name: "Filters 1 of 4 cards" });
      if (!(await reach.isVisible())) {
        await page.getByRole("button", { name: /^Filters Country/ }).click();
        // This press also closes the list that was open before.
        await expect(reach).toHaveAttribute("aria-expanded", "false");
      }
      if ((await reach.getAttribute("aria-expanded")) !== "true") {
        await reach.click();
      }
      await expect(page.getByRole("group", { name: "Cards and Country" })).toBeVisible();
    });
    await page.goto(`/dashboards/${dashboard.id}/edit`);
    await expectAccessible(page, async () => {
      await complete();
      await expect(page.getByRole("button", { name: "Add text" })).toBeVisible();
    });
  });

  test("events and their form can be used by everyone", async ({ page, library }) => {
    const { dashboard } = await sales(library);
    const name = unique("New shop");
    // Not in the first folder, whose events are on the charts of every other test.
    const folder = await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Shop") });
    await library.send("POST", "/api/library/move", {
      items: [{ kind: "dashboard", id: dashboard.id }],
      folder_id: folder.id,
    });
    await library.send("POST", "/api/events", {
      name,
      day: "2024-10-10",
      description: "With a new checkout",
      folder_id: folder.id,
    });
    await page.goto("/events");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("row", { name })).toBeVisible();
    });
    await page.getByRole("button", { name: "New event" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByLabel("Folder")).toBeVisible();
    });
    const address = unique("Deployments");
    await page.goto("/events/addresses");
    await page.getByRole("button", { name: "New address" }).first().click();
    await page.getByLabel("Name", { exact: true }).fill(address);
    await page.getByLabel("Folder").selectOption(folder.id);
    await page.getByRole("button", { name: "Create address" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByLabel("Secret", { exact: true })).toBeVisible();
    });
    await page.getByRole("button", { name: "Done" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("button", { name: `More for ${address}` })).toBeVisible();
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("toolbar", { name: "Events" }).getByRole("button", { name })).toBeVisible();
    });
  });

  test("a question in SQL, its past queries and a table can be used by everyone", async ({ page, library }) => {
    const { countries } = await sales(library);
    await page.goto(`/questions/${countries.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("list", { name: /^Bar chart/ })).toBeVisible();
    });
    await page.getByRole("tab", { name: "Table" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("grid")).toBeVisible();
    });

    await page.getByRole("button", { name: "Recent queries", exact: true }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("listitem").filter({ hasText: countries.name }).first()).toBeVisible();
    });
    await page.getByRole("searchbox", { name: "Search SQL and questions" }).fill("nobody wrote this");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("heading", { name: "Nothing found" })).toBeVisible();
    });
    await page.getByRole("dialog").getByRole("button", { name: "Close" }).click(); // Escape would only empty the search first.

    const tree = page.getByRole("tree");
    await tree.getByRole("treeitem", { name: /^orders/ }).click();
    await expect(page.getByRole("button", { name: "Preview" })).toBeVisible();
    await page.getByRole("button", { name: "Preview" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("grid", { name: "Rows of orders" })).toBeVisible();
    });
  });

  test("the AI SQL assistant can be used by everyone", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql", allow_sql_help: true });
    await page.goto(`/questions/new?connection=${connection.id}`);
    await expect(page.getByRole("textbox", { name: /^SQL of/ })).toBeFocused();
    await page.keyboard.insertText("select 1");
    await page.getByRole("button", { name: "AI SQL assistant" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("menuitem", { name: /^Describe/ })).toBeVisible();
    });
    await page.getByRole("menuitem", { name: /^Describe/ }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByLabel("What do you want to know?").fill("Orders of each country");
    await dialog.getByRole("button", { name: "Read what is sent" }).click();
    await expectAccessible(page, async () => {
      await expect(dialog.getByRole("region", { name: "What is sent" })).toBeVisible();
    });
    await dialog.getByRole("button", { name: "Send", exact: true }).click();
    await expectAccessible(page, async () => {
      await expect(dialog.getByRole("button", { name: "Use this SQL" })).toBeVisible();
    });
  });

  test("lookup tables can be used by everyone", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const name = unique("goals").replaceAll(" ", "_");
    await library.send("POST", "/api/lists", {
      connection_id: connection.id,
      name,
      text: "customer\tgoal\n1\t2,5\n2\t",
    });
    const rows = page.getByRole("region", { name: `Rows of ${name}` });
    await page.goto("/lists");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("button", { name, exact: true })).toBeVisible();
    });
    await page.getByRole("button", { name, exact: true }).click();
    await expectAccessible(page, async () => {
      await expect(rows).toBeVisible();
    });
    await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();
    await page.getByRole("button", { name: "New lookup table" }).click();
    await page.getByLabel("Cells", { exact: true }).fill("place\tamount\nBonn\t1.234");
    await expectAccessible(page, async () => {
      await expect(page.getByText(/can mean 1\.234 or 1234/)).toBeVisible();
    });
  });

  test("a preview without rows can be used by everyone", async ({ page, library }) => {
    await using database = await connect(metadata.login);
    const schema = unique("empty").replace(" ", "_");
    await database.client.query(`
      CREATE SCHEMA ${schema};
      CREATE MATERIALIZED VIEW ${schema}.unfilled AS SELECT 1 AS n WITH NO DATA;
      CREATE VIEW ${schema}.broken AS SELECT 1 / (n - n) AS n FROM generate_series(1, 2) n;
      GRANT USAGE ON SCHEMA ${schema} TO reader; GRANT SELECT ON ALL TABLES IN SCHEMA ${schema} TO reader`);
    try {
      const connection = await library.connection({ default_access: "explore" });
      await page.goto(`/connections/${connection.id}`);
      for (const [view, title] of [
        ["unfilled", "This view has no data yet"],
        ["broken", "The query failed"],
      ] as const) {
        await page.getByRole("searchbox", { name: "Search tables and columns" }).fill(`${schema}.${view}`);
        await page
          .getByRole("tree")
          .getByRole("treeitem", { name: new RegExp(`^${view}\\b`) })
          .click();
        await page.getByRole("button", { name: "Preview" }).click();
        await expectAccessible(page, async () => {
          await expect(page.getByRole("dialog").getByText(title)).toBeVisible();
        });
        await page.keyboard.press("Escape");
      }
    } finally {
      await database.client.query(`DROP SCHEMA ${schema} CASCADE`);
    }
  });

  test("the builder can be used by everyone", async ({ page, library }) => {
    const { connection } = await sales(library);
    const customers = { alias: "customers", schema: "public", table: "customers" };
    const question = await library.built(connection, {
      source: customers,
      columns: [{ alias: "customers", column: "country" }, { aggregate: "count" }],
      filters: [{ alias: "customers", column: "newsletter", operator: "equals", operands: ["true"] }],
      sorts: [{ column: 1, descending: true }],
      row_limit: 10,
    });
    await page.goto(`/questions/${question.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("grid")).toBeVisible();
    });
    // A phone shows the answer or the definition.
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByRole("button", { name: "Change" }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("region", { name: "Question", exact: true })).toBeVisible();
    });
  });

  test("lists and the library can be used by everyone", async ({ page, library }) => {
    const { dashboard, countries } = await sales(library);
    await page.goto(listed("dashboards", dashboard.name));
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name: dashboard.name }).first()).toBeVisible();
    });
    await page.goto(listed("questions", countries.name));
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name: countries.name }).first()).toBeVisible();
    });
    await page.goto(listed("library", countries.name));
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name: countries.name }).first()).toBeVisible();
    });
  });

  test("alerts and reports can be used by everyone", async ({ page, library }) => {
    const { dashboard, countries } = await sales(library);
    await page.goto(`/questions/${countries.id}`);
    await page.getByRole("button", { name: "More for this question" }).click();
    await page.getByRole("menuitem", { name: "Alerts" }).click();
    await page.getByRole("button", { name: "New alert" }).click();
    const alert = page.getByRole("dialog", { name: "Alerts" });
    const save = alert.getByRole("button", { name: "Save alert" });
    await expectAccessible(page, async () => {
      await expect(save).toBeVisible();
    });
    const name = unique("Many customers");
    await alert.getByLabel("Name", { exact: true }).fill(name);
    await alert.getByLabel("Column", { exact: true }).selectOption("customers");
    await alert.getByLabel("Upper limit").fill("10");
    await save.click();
    await expect(save).toBeHidden();
    await page.goto("/alerts");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("table", { name: "Alerts" }).getByRole("row", { name })).toBeVisible();
    });

    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await page.getByRole("menuitem", { name: "Reports" }).click();
    await page.getByRole("button", { name: "New report" }).click();
    const report = page.getByRole("dialog", { name: "Reports" });
    const send = report.getByRole("button", { name: "Save report" });
    await expectAccessible(page, async () => {
      await expect(send).toBeVisible();
    });
    await report.getByLabel("Name", { exact: true }).fill(name);
    await report.getByLabel("Email addresses").fill("someone@example.com");
    await send.click();
    await expect(send).toBeHidden();
    await page.goto("/reports");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("table", { name: "Reports" }).getByRole("row", { name })).toBeVisible();
    });
  });
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("users and settings can be used by everyone", async ({ page, library }) => {
    const { name } = await library.user("editor");
    await page.goto("/users");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name })).toBeVisible();
    });
    await page.goto("/settings");
    await expectAccessible(page, heading(page, "Settings"));
    await page.goto("/import");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("button", { name: "Preview import" })).toBeVisible();
    });
    await page.goto("/activity/queries");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("table", { name: "Queries" })).toBeVisible();
    });
    await page.goto("/account");
    await expectAccessible(page, heading(page, "Account"));
  });

  test("connections can be used by everyone", async ({ page, library }) => {
    const connection = await library.connection();
    await page.goto("/connections");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name: connection.name, exact: true })).toBeVisible();
    });
    await page.goto(`/connections/${connection.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByLabel("Host", { exact: true })).toBeVisible();
    });
    await page.goto(`/connections/${connection.id}/schema`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("treeitem", { name: /^orders/ })).toBeVisible();
    });
  });
});

// The colours of the others are derived in the same way. tokens.test.ts checks all of them.
for (const theme of ["fjord", "ink"]) {
  test(`the colours of ${theme} can be used by everyone`, async ({ page, library }) => {
    const { dashboard, countries, connection } = await sales(library);
    const person = await library.user("editor");
    await library.grant(connection, person, "sql");
    await signIn(page.context().request, person);
    expect((await page.request.put("/api/account/themes/chosen", { data: { ready: theme } })).status()).toBe(200);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("grid")).toBeVisible();
      await expect(page.getByText("Loading")).toHaveCount(0);
    });
    await page.goto(listed("questions", countries.name));
    await expectAccessible(page, async () => {
      await expect(page.getByRole("link", { name: countries.name }).first()).toBeVisible();
    });
    await page.goto(`/questions/${countries.id}`);
    await expectAccessible(page, async () => {
      await expect(page.getByRole("list", { name: /^Bar chart/ })).toBeVisible();
    });
    await page.goto("/account");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("list", { name: "Themes" })).toBeVisible();
    });
    await page.getByRole("button", { name: "New theme" }).click();
    await page.getByLabel("Accent", { exact: true }).fill("#ff8800");
    await expectAccessible(page, async () => {
      await expect(page.getByText(/looks like the colour of warnings/)).toBeVisible();
    });
  });
}
