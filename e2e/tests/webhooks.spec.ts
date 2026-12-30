import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

test.use({ role: "administrator" });

// Nothing here leaves the computer: the address is one that Plotgres always refuses. The
// integration tests send messages to a server of their own.
test("an administrator adds a webhook, which people can choose for an alert", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 422/);
  const name = unique("Stock");
  const section = page.getByRole("region", { name: "Webhooks", exact: true });
  await page.goto("/settings");
  await section.getByRole("button", { name: "Add a webhook" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("Name").fill(name);
  await dialog.getByLabel("Address", { exact: true }).fill("http://169.254.169.254/made-up");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByText("The address must start with https://")).toBeVisible();
  await dialog.getByLabel("Address", { exact: true }).fill("https://169.254.169.254/made-up");
  await screenshot(page, "webhook-form");
  await dialog.getByRole("button", { name: "Add", exact: true }).click();
  await expect(dialog.getByLabel(`Signing secret of ${name}`)).toHaveValue(/^whsec_/);
  await dialog.getByRole("button", { name: "Done" }).click();

  await section.getByRole("button", { name: `Send a test to ${name}` }).click();
  await expect(page.getByText(/leads to an address that Plotgres may not contact/).first()).toBeVisible();
  await screenshot(page, "webhook-refused");
  expect(await (await page.request.get("/api/webhooks")).text()).not.toContain("made-up");

  const question = await library.question(await library.connection(), "select 3 as items");
  await page.goto(`/questions/${question.id}`);
  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Alerts" }).click();
  await page.getByRole("button", { name: "New alert" }).click();
  const choice = page.getByRole("group", { name: "Webhooks" }).getByLabel(name);
  await expect(choice).not.toBeChecked();
  await choice.check();
  await screenshot(page, "webhook-in-an-alert");
});
