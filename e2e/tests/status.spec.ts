import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";

test("the status page shows that the server is ready", async ({ page }) => {
  await page.goto("/status");
  await expect(page.getByRole("heading", { name: "Server status" })).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Ready");
  await screenshot(page, "status");
});

test("the status page checks again", async ({ page, browserErrors }) => {
  browserErrors.expect(/ERR_FAILED/);
  // The first check gets no answer, so that the page looks different after the second.
  await page.route("**/readyz", (route) => route.abort());
  await page.goto("/status");
  await expect(page.getByRole("status")).toContainText("Unreachable");
  await page.unroute("**/readyz");

  const answer = page.waitForResponse("**/readyz");
  await page.getByRole("button", { name: "Check again" }).click();
  expect((await answer).status()).toBe(200);
  await expect(page.getByRole("status")).toContainText("Ready");
});

/** Average of everything visible, from 0 for black to 255 for white. */
async function brightness(page: Page) {
  const image = await page.screenshot({ animations: "disabled" });
  return page.evaluate(async (base64) => {
    const bytes = Uint8Array.from(atob(base64), (character) => character.charCodeAt(0));
    const bitmap = await createImageBitmap(new Blob([bytes]));
    const context = new OffscreenCanvas(bitmap.width, bitmap.height).getContext("2d");
    if (context === null) {
      throw new Error("The browser cannot draw");
    }
    context.drawImage(bitmap, 0, 0);
    const { data } = context.getImageData(0, 0, bitmap.width, bitmap.height);
    // Red, green, blue and opacity of each pixel.
    const colours = data.filter((_, index) => index % 4 < 3);
    return colours.reduce((sum, value) => sum + value, 0) / colours.length;
  }, image.toString("base64"));
}

test("the status page follows the theme of the system", async ({ page }) => {
  await page.goto("/status");
  await expect(page.getByRole("status")).toContainText("Ready");
  await page.emulateMedia({ colorScheme: "light" });
  await expect.poll(() => brightness(page)).toBeGreaterThan(192);
  await page.emulateMedia({ colorScheme: "dark" });
  await expect.poll(() => brightness(page)).toBeLessThan(64);
});
