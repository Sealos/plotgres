import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

const settings = (page: Page) => page.getByRole("form", { name: "Chart settings" });
const map = (page: Page) => page.getByRole("application", { name: /places?\. The arrow keys move the map/ });
const details = (page: Page) => page.getByRole("definition");

// The database of these tests has no PostGIS. Its types are in the integration tests.
const stores = `select * from (values
  ('Amsterdam', 'Shop', 912, 52.37, 4.9, 'kept'), ('Berlin', 'Shop', 1210, 52.52, 13.4, 'kept'), ('Bologna', 'Depot', 82, 44.49, 11.34, 'kept'), ('Online', 'Shop', 5, null, null, 'kept')
) as stores (name, kind, sales, lat, lng, note)`;
const visualization = {
  type: "map",
  latitude_column: "lat",
  longitude_column: "lng",
  group_column: "kind",
  size_column: "sales",
  show_legend: true,
  series: [{ column: "name", label: "" }],
};

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("columns with coordinates become a map, which keeps its settings", async ({ page, library }) => {
    const question = await library.question(await library.connection({ default_access: "sql" }), stores, {
      name: unique("Stores"),
    });
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(settings(page).getByRole("radio", { name: "Map", exact: true })).toBeChecked();
    await expect(settings(page).getByLabel("Latitude", { exact: true })).toHaveValue("lat");
    await expect(map(page)).toBeVisible();
    await expect(page.getByText("1 row has no place.")).toBeVisible();
    await settings(page).getByLabel("Size by").selectOption("sales");
    await settings(page).getByLabel("Colour by").selectOption("kind");
    await screenshot(page, "map-settings");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(settings(page).getByLabel("Size by")).toHaveValue("sales");
    await expect(map(page)).toBeVisible();
    // Another kind of chart has other roles for its columns.
    await settings(page).getByText("Bar", { exact: true }).click();
    await expect(settings(page).getByLabel("Horizontal axis")).toHaveValue("name");
  });

  test("GeoJSON becomes lines and areas", async ({ page, library }) => {
    const sql = `select 'Way' as name, '{"type": "LineString", "coordinates": [[4.9, 52.4], [13.4, 52.5]]}'::jsonb as shape
      union all select 'Field', '{"type": "Polygon", "coordinates": [[[5, 45], [9, 45], [9, 48], [5, 45]]]}'`;
    const question = await library.question(await library.connection({ default_access: "sql" }), sql, {
      name: unique("Shapes"),
      visualization: { type: "map", x_column: "shape", series: [{ column: "name" }] },
    });
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("button", { name: "Go through the places" }).click();
    await expect(details(page)).toHaveText(["Way", "Line with 2 points"]);
    await page.getByRole("button", { name: "Next place" }).click();
    await expect(details(page)).toHaveText(["Field", "Area with 4 points"]);
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a map works with the keyboard, has a table, and asks nobody else", async ({ page, library }) => {
    const connection = await library.connection();
    const places = await library.question(connection, stores, { name: unique("Stores"), visualization });
    const number = await library.question(connection, "select 5 as five", {
      name: unique("Five"),
      visualization: { type: "kpi", series: [{ column: "five", label: "" }] },
    });
    const requests: string[] = [];
    page.on("request", (request) => {
      requests.push(request.url());
    });

    const without = await library.dashboard([{ question: number }]);
    await page.goto(`/dashboards/${without.id}`);
    await expect(page.getByRole("region", { name: number.name })).toContainText("5");
    expect(requests.filter((url) => /MapCanvas|outlines|api\/map/.test(url))).toEqual([]);

    const dashboard = await library.dashboard([{ question: places, height: 6 }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(map(page)).toBeVisible();
    await expect(page.getByRole("link", { name: "Natural Earth" })).toBeVisible();
    await page.getByRole("button", { name: "Go through the places" }).focus();
    await page.keyboard.press("Enter");
    await expect(details(page)).toHaveText(["Amsterdam", "Shop", "912", "52.37° N, 4.9° E"]);
    await page.getByRole("button", { name: "Next place" }).press("Enter");
    await expect(details(page).first()).toHaveText("Berlin");
    // What is switched off is not among them, and not shown any more.
    await page.getByRole("button", { name: "Shop", exact: true }).click();
    await expect(details(page)).toHaveCount(0);
    await page.getByRole("button", { name: "Go through the places" }).click();
    await expect(details(page).first()).toHaveText("Bologna");
    await expectAccessible(page, () => expect(details(page).first()).toHaveText("Bologna"));
    await screenshot(page, "map-dashboard");

    await page.getByRole("button", { name: "Show as table" }).click();
    await expect(page.getByRole("grid")).toContainText("Amsterdam");
    await page.getByRole("button", { name: "Show as map" }).click();
    await expect(map(page)).toBeVisible();
    const { origin } = new URL(page.url());
    expect(requests.filter((url) => !url.startsWith(origin) && !url.startsWith("data:"))).toEqual([]);
  });

  test("a map without places says why", async ({ page, library }) => {
    const nowhere = await library.question(await library.connection(), "select 120000 as lat, 480000 as lng", {
      name: unique("Elsewhere"),
      visualization: { ...visualization, group_column: null, size_column: null, series: [] },
    });
    const dashboard = await library.dashboard([{ question: nowhere }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByText("1 place is not on Earth: its coordinates are not valid degrees.")).toBeVisible();
  });
});
