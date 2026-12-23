import { accounts, metadata, url } from "../environment.ts";
import { expect, screenshot, signIn, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { hasNoMail, mailTo } from "../mail.ts";
import { choosePassword, elsewhere, signInOnPage } from "../people.ts";
import { connect } from "../sample.ts";

const password = "four made-up words";
const addressOf = (name: string) => `${name.replaceAll(" ", ".").toLowerCase()}@example.com`;

test.use({ role: "administrator" });

test("a new user gets the link by email", async ({ page, browser }) => {
  const name = unique("Nora <b>New</b>");
  const email = addressOf(unique("nora"));
  await page.goto("/users");
  await page.getByRole("button", { name: "Add user" }).click();
  await page.getByLabel("Name", { exact: true }).fill(name);
  await page.getByLabel("Email", { exact: true }).fill(email);
  await expect(page.getByLabel("Send the link by email")).toBeChecked();
  await screenshot(page, "email-add-user");
  await page.getByRole("dialog").getByRole("button", { name: "Add user" }).click();
  await expect(page.getByText(`on its way to ${email}`).first()).toBeVisible();

  const mail = await mailTo(email);
  expect(mail).toMatchObject({ subject: "Choose your password for Plotgres", from: "Plotgres <plotgres@example.com>" });
  expect(mail.link.startsWith(`${url}/choose-password#`)).toBe(true);
  expect(mail.text).toContain(`Hello ${name},`);
  expect(mail.html).toContain("Nora &lt;b&gt;New&lt;/b&gt;");

  await page.getByLabel("Search users").fill(name);
  await page.getByRole("link", { name }).click();
  await expect(page.getByText(`The last email to ${email} was sent`)).toBeVisible();
  await screenshot(page, "email-invited-user");

  await using other = await elsewhere(browser);
  await choosePassword(other.page, mail.link, password);
  await signIn(other.page.request, { name, email, password });

  // How the message looks.
  await other.page.setContent(mail.html);
  await expect(other.page.getByRole("link", { name: "Choose a password" })).toBeVisible();
  await other.page.screenshot({ path: `test-results/${process.env.DOCKER_PREFIX ?? ""}/screenshots/email-message.png` });

  // A reset sends another one, and the first link stays used.
  await page.reload();
  await page.getByRole("button", { name: "Reset password" }).click();
  await screenshot(page, "email-reset-password");
  await page.getByRole("alertdialog").getByRole("button", { name: "Reset password" }).click();
  const second = await mailTo(email, 2);
  expect(second.text).toContain("An administrator reset your password");
  expect((await other.page.request.get("/api/account")).status()).toBe(401);
  // The page is loaded again, because only the part after the # is another one.
  await other.page.goto("/status");
  await choosePassword(other.page, second.link, "another made-up password");
});

test("someone who forgot the password gets a link, and a stranger learns nothing", async ({ library, browser }) => {
  const user = await library.user("viewer");
  await using other = await elsewhere(browser);
  const { page } = other;
  await using signedIn = await elsewhere(browser);
  await signIn(signedIn.page.request, user);

  await page.goto("/");
  await screenshot(page, "email-sign-in");
  await page.getByRole("link", { name: "Get a link by email" }).click();
  await screenshot(page, "email-forgot-password");
  const nobody = addressOf(unique("nobody"));
  const answers: string[] = [];
  for (const email of [nobody, user.email]) {
    await page.goto("/forgot-password");
    await page.getByLabel("Email").fill(email);
    await page.getByRole("button", { name: "Send link" }).click();
    await expect(page.getByRole("heading", { name: "Look at your email" })).toBeFocused();
    answers.push((await page.getByRole("main").innerText()).replace(email, ""));
  }
  expect(answers[0]).toBe(answers[1]);
  await screenshot(page, "email-link-asked-for");

  const { link, text } = await mailTo(user.email);
  expect(text).toContain("Someone asked for a new password");
  expect(await hasNoMail(nobody)).toBe(true);
  // Asking changed nothing.
  expect((await signedIn.page.request.get("/api/account")).status()).toBe(200);
  await choosePassword(page, link, password);
  expect((await signedIn.page.request.get("/api/account")).status()).toBe(401);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await signInOnPage(page, user.email, password);
  await expect(page.getByRole("navigation", { name: "Main" })).toBeVisible();
});

test("an administrator sees the settings and sends a test", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  await page.goto("/");
  await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Settings" }).click();
  await expect(page.getByText("mail, port 1025")).toBeVisible();
  await page.getByRole("button", { name: /^Send a test/ }).click();
  await expect(page.getByText("The server accepted a test message").first()).toBeVisible();
  expect((await mailTo(accounts.administrator.email)).subject).toBe("Plotgres can send email");
  expect(await (await page.request.get("/api/email")).text()).not.toContain("smtp-password");

  // The server restricts who can get email.
  await page.goto("/users");
  await page.getByRole("button", { name: "Add user" }).click();
  await page.getByLabel("Name", { exact: true }).fill("Someone Else");
  await page.getByLabel("Email", { exact: true }).fill("someone@example.org");
  await page.getByRole("dialog").getByRole("button", { name: "Add user" }).click();
  await expect(page.getByText("Plotgres may not send email to this domain.")).toBeVisible();
});

test("the list of messages says why one was not sent", async ({ page, library }) => {
  const user = await library.user("viewer");
  await library.send("POST", `/api/users/${user.id}/password-link`, { has_password: true, send_email: true });
  await mailTo(user.email);
  await page.goto("/settings");
  await expect(page.getByRole("row", { name: user.email })).toContainText("Sent");
  // The mail server here refuses nobody, so this only changes what is stored.
  await using database = await connect(metadata.login, metadata.database);
  await database.client.query(
    "UPDATE plotgres.deliveries SET status = 'failed', error = 'The server refused the recipient: 550 no such mailbox.' WHERE user_id = $1",
    [user.id],
  );
  await page.reload();
  await expect(page.getByText("550 no such mailbox")).toBeVisible();
  await screenshot(page, "email-settings");
});

test.describe("on a phone", () => {
  test.use({ viewport: { width: 375, height: 740 }, hasTouch: true, isMobile: true });

  test("the pages for email fit", async ({ page }) => {
    for (const [path, ready, name] of [
      ["/settings", page.getByRole("button", { name: /^Send a test/ }), "email-settings-phone"],
      ["/forgot-password", page.getByRole("button", { name: "Send link" }), "email-forgot-password-phone"],
    ] as const) {
      await page.goto(path);
      await expect(ready).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth), path).toBeLessThanOrEqual(375);
      await screenshot(page, name);
    }
  });
});
