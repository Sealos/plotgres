import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";

import { expect, type Locator, type Page, test } from "@playwright/test";

// The questions and dashboards that docs/chart-examples.md shows and links to.
const directory = join(import.meta.dirname, "../../docs/examples/charts");
const read = (kind: "questions" | "dashboards") =>
  readdirSync(join(directory, kind)).map((file) => {
    const text = readFileSync(join(directory, kind, file), "utf8");
    const field = (name: string) => new RegExp(`^${name}: (.+)$`, "m").exec(text)?.[1] ?? "";
    return {
      id: field("id"),
      name: field("name"),
      type: /^visualization:\n {2}type: (\w+)/m.exec(text)?.[1],
      cards: [...text.matchAll(/^ {4}question: (.+)$/gm)].map(([, id]) => id),
    };
  });
const questions = read("questions");
const dashboards = read("dashboards");

const open = (page: Page, example: string) => page.goto(`/demo/?example=${example}`);
const title = (page: Page, name: string) => page.getByRole("heading", { name, exact: true, level: 1 });

/** What a chart of this type has when it is drawn. Every other one, also of a new type, is a picture or a list. */
function drawn(card: Locator, type = ""): Locator {
  switch (type) {
    case "kpi":
      return card.getByText(/^€?\d[\d,.]*$/);
    case "table":
      return card.getByRole("gridcell");
    case "pivot":
    case "cohort":
      return card.getByRole("table");
    case "map":
    case "regions":
      return card.getByRole("application", { name: /places/ });
    case "histogram":
      return card.getByRole("img", { name: /^Histogram of total, with \d+ groups from €0 to / });
    case "sankey":
      return card.getByRole("img", {
        name: /^Sankey diagram of Customers, from bought to bought_next, with \d+ names/,
      });
    case "sunburst":
      return card.getByRole("img", {
        name: /^Sunburst of Revenue by channel, country and category, €[\d,.]+ in total: /,
      });
    case "treemap":
      return card.getByRole("img", { name: /^Treemap of Revenue by Category and Product, €[\d,.]+ in total: / });
    case "waterfall":
      return card.getByRole("img", {
        name: /^Waterfall chart of Sales by step, with \d+ steps\. Accessories: \+€.*Cancelled: [-−]€/,
      });
    default:
      return card
        .getByRole("img")
        .or(card.getByRole("list"))
        .or(card.getByRole("application"))
        .or(card.getByRole("table"));
  }
}

for (const { id, name, cards } of dashboards) {
  test(`the link to "${name}" opens it, and every chart is drawn`, async ({ page }) => {
    await open(page, id);
    await expect(title(page, name)).toBeVisible();
    await expect(page).toHaveURL(/\/demo\/dashboards\/[\da-f-]{36}$/);
    expect(cards.length).toBeGreaterThan(0);
    for (const card of cards) {
      const question = questions.find((each) => each.id === card);
      const region = page.getByRole("region", { name: question?.name ?? "", exact: true });
      await region.scrollIntoViewIfNeeded();
      await expect(drawn(region, question?.type).first()).toBeVisible();
    }
    // They are in a folder that the list beside the page shows.
    await expect(page.getByText("Chart examples", { exact: true }).first()).toBeVisible();
  });
}

test("a link can open a question, and a wrong one opens the first dashboard", async ({ page }) => {
  await open(page, "late-parcels");
  await expect(page).toHaveURL(/\/demo\/questions\/[\da-f-]{36}$/);
  await expect(page.getByRole("img", { name: /^Line chart/ })).toBeVisible();
  await open(page, "no-such-example");
  await expect(title(page, "Coffee and tea")).toBeVisible();
  // Two of the same name would confuse people.
  const names = await page.evaluate(async () =>
    ((await (await fetch("/api/questions")).json()) as { questions: { name: string }[] }).questions.map(
      ({ name }) => name,
    ),
  );
  expect(names.filter((name, i) => names.indexOf(name) !== i)).toEqual([]);
});

test("every question is on one of the dashboards", () => {
  expect(questions.map(({ id }) => id).filter((id) => !dashboards.some(({ cards }) => cards.includes(id)))).toEqual([]);
});
