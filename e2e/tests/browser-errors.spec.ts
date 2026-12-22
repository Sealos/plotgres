import { development } from "../environment.ts";
import { expect, test } from "../fixtures.ts";

// Every test relies on this check, so it is tested too.
test("errors in the browser are noticed", async ({ page, browserErrors }) => {
  test.skip(development, "Vite does not send the content security policy");
  await page.goto("/status");
  await page.evaluate(() => {
    const script = document.createElement("script");
    script.textContent = "window.injected = true";
    document.body.append(script);
    console.error("from the console");
    setTimeout(() => {
      throw new Error("not caught");
    });
  });
  const errors = [/Content security policy: script-src-elem blocked inline/, /from the console/, /not caught/];
  for (const error of errors) {
    await expect.poll(() => browserErrors.unexpected()).toContainEqual(expect.stringMatching(error));
  }
  browserErrors.expect(/./);
});
