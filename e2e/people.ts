import { randomInt } from "node:crypto";

import type { Browser, Page } from "@playwright/test";

import { expect, signedOut } from "./fixtures.ts";

/** Another person at another browser. */
export async function elsewhere(browser: Browser) {
  // Failed attempts count for an address, so each run has its own.
  const address = `198.18.${String(randomInt(256))}.${String(randomInt(256))}`;
  const context = await browser.newContext({
    storageState: signedOut,
    extraHTTPHeaders: { "X-Forwarded-For": address },
  });
  return { page: await context.newPage(), [Symbol.asyncDispose]: () => context.close() };
}

/** Opens a link where nobody is signed in. Whoever chose a password is signed in then. */
export async function choosePassword(page: Page, link: string, chosen: string) {
  await page.goto(link);
  await page.getByLabel("New password", { exact: true }).fill(chosen);
  await page.getByRole("button", { name: "Save password" }).click();
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
}

export async function signInOnPage(page: Page, email: string, given: string) {
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password", { exact: true }).fill(given);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}
