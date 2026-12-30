import type { Page } from "@playwright/test";

import { metadata, url } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { listed, unique } from "../library.ts";
import { mailTo } from "../mail.ts";
import { connect } from "../sample.ts";

const row = (page: Page, name: string) => page.getByRole("table", { name: "Alerts" }).getByRole("row", { name });
const phone = { width: 390, height: 844 };
const desktop = { width: 1280, height: 720 };

/** Lets the next time of an alert come. An instance looks once a minute. */
async function passTime(name: string) {
  await using database = await connect(metadata.login, metadata.database);
  await database.client.query(
    `UPDATE plotgres.schedules SET next_run_at = now() - interval '1 second', due_at = now() - interval '1 second'
      WHERE id = (SELECT schedule_id FROM plotgres.alerts WHERE name = $1)`,
    [name],
  );
}

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("an alert is tried, saved, checked and told by email", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 422/);
    // An instance looks for what is due only once a minute.
    test.setTimeout(180_000);
    const connection = await library.connection({ default_access: "view" });
    const question = await library.question(connection, "select count(*) as orders from orders", {
      name: unique("Number of orders"),
    });
    const name = unique("Many orders");
    const recipient = `${name.replaceAll(" ", ".").toLowerCase()}@example.com`;
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("button", { name: "Alerts" }).click();
    await page.getByRole("button", { name: "New alert" }).click();
    const dialog = page.getByRole("dialog", { name: "Alerts" });
    await dialog.getByLabel("Upper limit").fill("10");
    await expect(
      dialog.getByRole("button", { name: `Use this name: ${question.name}: orders is above 10` }),
    ).toBeVisible();
    // A viewer learns no address but the own one.
    await expect(dialog.getByRole("button", { name: "Add me" })).toBeVisible();
    await expect(dialog.getByRole("button", { name: "Add a person" })).toBeHidden();
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await dialog.getByRole("button", { name: "Try it" }).click();
    // The only column with numbers is chosen.
    await expect(dialog.getByLabel("Column", { exact: true })).toHaveValue("orders");
    // What was entered is not lost by accident.
    await page.keyboard.press("Escape");
    const leaving = page.getByRole("alertdialog", { name: "Leave without saving?" });
    await leaving.getByRole("button", { name: "Cancel" }).click();
    await expect(leaving).toBeHidden();
    await expect(dialog.getByText(/The condition is met now\. orders: \d+ in the first row\./)).toBeVisible();
    await screenshot(page, "alert-form");
    await dialog.getByLabel("Email addresses").fill("someone@example.org");
    await dialog.getByRole("button", { name: "Save alert" }).click();
    await expect(
      dialog.getByText("The settings of Plotgres do not allow messages to someone@example.org."),
    ).toBeVisible();
    await dialog.getByLabel("Email addresses").fill(recipient);
    await dialog.getByText("What messages say besides the name").click();
    await dialog.getByLabel("The value, or the number of rows").check();
    await screenshot(page, "alert-form-messages");
    await page.setViewportSize(phone);
    await screenshot(page, "alert-form-phone");
    await page.setViewportSize(desktop);
    await dialog.getByRole("button", { name: "Save alert" }).click();
    await expect(row(page, name)).toContainText("Not checked yet");
    await screenshot(page, "alerts-of-a-question");
    await dialog.getByRole("button", { name: "Close", exact: true }).click();

    await passTime(name);
    await expect
      .poll(
        async () => {
          await page.goto("/alerts");
          return row(page, name).textContent();
        },
        { timeout: 90_000, intervals: [2000] },
      )
      .toContain("Triggered");
    const mail = await mailTo(recipient);
    expect(mail.subject).toBe(`Alert: ${name}`);
    expect(mail.text).toMatch(/orders: \d+/);
    expect(mail.text).toContain(`${url}/questions/${question.id}`);
    expect(mail.text).toContain("This alert belongs to");
    // Only what was chosen.
    expect(mail.text).not.toContain(question.name);
    expect(mail.text).not.toContain("above");

    await row(page, name)
      .getByRole("button", { name: `Actions for ${name}` })
      .click();
    await page.getByRole("menuitem", { name: "History" }).click();
    await expect(page.getByRole("table", { name: "Checks" })).toContainText(`${recipient}: sent`);
    await screenshot(page, "alert-history");
    await page.getByRole("button", { name: "Close", exact: true }).click();
    await row(page, name)
      .getByRole("button", { name: `Actions for ${name}` })
      .click();
    await page.getByRole("menuitem", { name: "Mute for a day" }).click();
    await expect(row(page, name)).toContainText("Muted until tomorrow");
    await page.setViewportSize(phone);
    await screenshot(page, "alerts-phone");

    await row(page, name).getByRole("link", { name }).click();
    const strip = page.getByRole("group", { name: "Alerts" });
    await expect(strip).toContainText(`${name} Triggered`);
    await screenshot(page, "question-with-alert-phone");
    await page.setViewportSize(desktop);
    await expect(page.getByRole("grid")).toBeVisible();
    await screenshot(page, "question-with-alert");
  });
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("the alerts of everybody are listed, and one is paused", async ({ page, library }) => {
    const connection = await library.connection();
    const question = await library.question(connection, "select 1 as one", { name: unique("One") });
    const name = unique("Nothing left");
    await library.send("POST", `/api/questions/${question.id}/alerts`, {
      name,
      condition: { kind: "no_rows" },
      schedule: { frequency: "daily", time: "07:00", time_zone: "Europe/Rome" },
      repeat: { kind: "once" },
      include: { question: false, condition: false, value: false },
      destinations: [],
    });
    await page.goto(listed("questions", question.name));
    await expect(page.getByRole("link", { name: question.name })).toBeVisible(); // Keys do nothing before the page is there.
    // Two keys lead there, and the first letter belongs to the activity.
    await page.keyboard.press("g");
    await page.keyboard.press("l");
    await expect(page).toHaveURL(/\/alerts$/);
    await page.getByLabel("Search alerts").fill(name);
    await expect(row(page, name)).toContainText("Every day at 07:00, Europe/Rome");
    await row(page, name)
      .getByRole("button", { name: `Actions for ${name}` })
      .click();
    await screenshot(page, "alerts-actions");
    await page.getByRole("menuitem", { name: "Pause" }).click();
    await expect(row(page, name)).toContainText("The owner paused it.");
    await page.getByLabel("Search alerts").fill("");
    await screenshot(page, "alerts-administrator");
  });
});
