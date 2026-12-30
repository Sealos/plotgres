import { createHmac } from "node:crypto";

import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { elsewhere, signInOnPage } from "../people.ts";

const password = "four made-up words";
const another = "four other made-up words";

test.use({ role: "administrator" });

/** What an authenticator app shows. `later` is in periods of 30 seconds: each code works once, and the next one works already. */
function codeOf(key: string, later = 0): string {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bits = key
    .replaceAll(" ", "")
    .split("")
    .map((letter) => alphabet.indexOf(letter).toString(2).padStart(5, "0"))
    .join("");
  const secret = Buffer.from(bits.match(/.{8}/g)?.map((byte) => parseInt(byte, 2)) ?? []);
  const period = Buffer.alloc(8);
  period.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000) + later));
  const sum = createHmac("sha1", secret).update(period).digest();
  const start = (sum.at(-1) ?? 0) & 15;
  return String((sum.readUInt32BE(start) & 0x7fffffff) % 1_000_000).padStart(6, "0");
}

const appCode = (page: Page) => page.getByLabel("Code from your authenticator app");

async function signOut(page: Page) {
  expect(
    (
      await page.request.delete("/api/session", {
        headers: { "Content-Type": "application/json", Origin: new URL(page.url()).origin },
      })
    ).status(),
  ).toBe(204);
  await page.goto("/");
}

test("a person adds a second factor, signs in with it, and an administrator resets it", async ({
  page,
  request,
  browser,
}) => {
  const email = `${unique("factor").replaceAll(" ", "-").toLowerCase()}@example.com`;
  const created = await request.post("/api/users", { data: { email, name: "Fay", role: "viewer", password } });
  expect(created.status()).toBe(201);
  const { id } = (await created.json()) as { id: string };

  await using other = await elsewhere(browser);
  const fay = other.page;
  await fay.goto("/account");
  await signInOnPage(fay, email, password);
  await fay.getByRole("button", { name: "Set up an app" }).click();
  const dialog = fay.getByRole("dialog");
  await dialog.getByLabel("Your password", { exact: true }).fill(password);
  await dialog.getByRole("button", { name: "Continue" }).click();
  await expect(dialog.getByRole("img", { name: "QR code for the authenticator app" })).toBeVisible();
  const key = (await dialog.getByText(/^[A-Z2-7]{4}( [A-Z2-7]{4}){7}$/).textContent()) ?? "";
  await dialog.getByLabel("Code that the app shows").fill(codeOf(key));
  await dialog.getByRole("button", { name: "Turn on" }).click();
  const listed = dialog.getByRole("list", { name: "Recovery codes" }).getByRole("listitem");
  await expect(listed).toHaveCount(10);
  const codes = await listed.allTextContents();
  await dialog.getByLabel("I have stored the codes").check();
  await dialog.getByRole("button", { name: "Continue" }).click();
  await expect(fay.getByText(/You have 10 recovery codes left/)).toBeVisible();

  await signOut(fay);
  await signInOnPage(fay, email, password);
  await expect(fay.getByRole("heading", { name: "Enter your code" })).toBeFocused();
  await screenshot(fay, "second-factor-code");
  await appCode(fay).fill(codeOf(key, 1));
  await fay.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(fay.getByRole("heading", { name: "Enter your code" })).toBeHidden();

  await signOut(fay);
  await signInOnPage(fay, email, password);
  await fay.getByRole("button", { name: "Use a recovery code" }).click();
  await fay.getByLabel("Recovery code").fill(codes[0] ?? "");
  await fay.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(fay.getByRole("heading", { name: "Enter your code" })).toBeHidden();

  // A new password does not get anybody past it.
  await page.goto(`/users/${id}`);
  await page.getByRole("button", { name: "Reset password" }).click();
  await page.getByRole("alertdialog").getByLabel("Send the link by email").uncheck();
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset password" }).click();
  const link = await page.getByLabel("Link", { exact: true }).inputValue();
  await fay.goto(link);
  await fay.getByLabel("New password", { exact: true }).fill(another);
  await fay.getByRole("button", { name: "Save password" }).click();
  await expect(fay.getByRole("heading", { name: "Enter your code" })).toBeFocused();
  expect((await fay.request.get("/api/account")).status()).toBe(401);
  await fay.getByRole("button", { name: "Use a recovery code" }).click();
  await fay.getByLabel("Recovery code").fill(codes[1] ?? "");
  await fay.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(fay.getByRole("navigation", { name: "Main" })).toBeVisible();
  await signOut(fay);

  await page.goto(`/users/${id}`);
  await page.getByRole("button", { name: "Reset two-factor authentication" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset two-factor authentication" }).click();
  await expect(page.getByText("Fay has no two-factor authentication any more.").first()).toBeVisible();
  await expect(page.getByRole("button", { name: "Reset two-factor authentication" })).toHaveCount(0);
  await fay.goto("/");
  await signInOnPage(fay, email, another);
  await expect(fay.getByRole("heading", { name: "Sign in" })).toBeHidden();
});
