import { expect, screenshot, test } from "../fixtures.ts";

test.use({ role: "administrator" });

// Nothing here sends a message: that would reach the real Slack. The integration tests do it
// with a server of their own. This is one test, because there is only one workspace.
test("an administrator connects Slack and disconnects it", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  const section = page.getByRole("region", { name: "Slack", exact: true });
  await page.goto("/settings");
  await expect(section.getByText("Slack is not connected.")).toBeVisible();
  await section.getByLabel("Webhook address", { exact: true }).fill("https://example.com/services/T/B/made-up");
  await section.getByRole("button", { name: "Connect Slack" }).click();
  await expect(section.getByText("The address must be one of an incoming webhook")).toBeVisible();
  await screenshot(page, "slack-refused");

  await section.getByLabel("Connect with").selectOption("bot_token");
  await section.getByLabel("Bot token", { exact: true }).fill("xoxb-made-up-token");
  await section.getByLabel("Default channel").fill("alerts");
  await section.getByLabel("Other channels").fill("#sales, C0123456789");
  await section.getByRole("button", { name: "Connect Slack" }).click();
  await expect(section.getByText("#alerts, #sales, C0123456789")).toBeVisible();
  await expect(section.getByRole("button", { name: "Send a test to Slack" })).toBeVisible();
  expect(await (await page.request.get("/api/slack")).text()).not.toContain("made-up");
  await screenshot(page, "slack-connected");

  await page.setViewportSize({ width: 375, height: 740 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);
  await screenshot(page, "slack-connected-phone");

  await section.getByRole("button", { name: "Disconnect" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "Disconnect" }).click();
  await expect(section.getByText("Slack is not connected.")).toBeVisible();
  await expect(section).toBeFocused();
});
