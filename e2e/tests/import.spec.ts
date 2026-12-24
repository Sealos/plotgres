import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { startRecordedMetabase } from "../recorded.ts";

test.use({ role: "administrator" });

async function look(page: Page, { address, key }: { address: string; key: string }) {
  await page.goto("/import");
  await expect(page.getByRole("heading", { name: "Where from" })).toBeVisible();
  // It is there once something was imported.
  const earlier = page.getByLabel("Installation", { exact: true });
  if (await earlier.isVisible()) {
    await earlier.selectOption("Another one");
  }
  await page.getByLabel("Address", { exact: true }).fill(address);
  await page.getByLabel("Key of an administrator", { exact: true }).fill(key);
  await page.getByRole("button", { name: "Look at what is there" }).click();
  await expect(page.getByRole("heading", { name: "What was found" })).toBeVisible();
}

test("an administrator imports from Metabase, and nothing is there twice", async ({ page, library }) => {
  const metabase = await startRecordedMetabase();
  try {
    const name = unique("Shop");
    await library.connection({ name });
    await look(page, metabase);
    await expect(page.getByText(/^New: \d+ questions and 2 dashboards$/)).toBeVisible();
    await page.getByLabel("Shop", { exact: true }).selectOption(`Use ${name}`);
    await page.getByRole("button", { name: "Look again" }).click();
    await expect(page.getByText("You changed something")).toBeHidden();
    await screenshot(page, "import-report");
    await page.getByRole("button", { name: "Import", exact: true }).click();
    await expect(page.getByRole("heading", { name: "Imported" })).toBeVisible();

    const items = page.getByRole("list", { name: "Questions and dashboards" });
    await items.getByRole("link", { name: "How it looks" }).click();
    await page.getByRole("tab", { name: "Tables" }).click();
    await expect(page.getByRole("heading", { name: "Rules" })).toBeVisible();
    await expect(page.getByRole("link", { name: "More" })).toHaveAttribute("href", "https://example.org/rules");
    await screenshot(page, "imported-dashboard");

    await look(page, metabase);
    await expect(page.getByText(/^Not changed: \d+ questions and 2 dashboards$/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Import", exact: true })).toBeDisabled();
    // The sample shop has customers with a country too, so this one runs.
    await items.getByRole("link", { name: "Places" }).click();
    await expect(page.getByRole("application", { name: /places?\. The arrow keys move the map/ })).toBeVisible();
  } finally {
    await metabase.stop();
  }
});
