// Import test and expect from here, not from Playwright.
import { execFile } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { promisify } from "node:util";

import { test as base, expect, type APIRequestContext, type BrowserContext, type Page } from "@playwright/test";

import { accounts, prefix, serverContainer, url, type Account, type Role } from "./environment.ts";
import { Library } from "./library.ts";
import { stayBelow, takeStrayed, watchPath } from "./path.ts";

export { expect };

type StorageState = Awaited<ReturnType<BrowserContext["storageState"]>>;

/**
 * For new contexts in which someone else signs in. Otherwise they have the cookie of the
 * test, whose session the server then replaces.
 */
export const signedOut: StorageState = { cookies: [], origins: [] };

export interface Options {
  /** Who `page` and `request` are signed in as. Nobody by default. */
  role: Role | undefined;
}

interface Fixtures {
  /** Errors in the browser, which fail the test unless it expects them. */
  browserErrors: BrowserErrors;
  /** Creates connections, questions, dashboards and users as the administrator, whoever `page` is. */
  library: Library;
  serverLog: undefined;
}

interface WorkerFixtures {
  belowPath: undefined;
  sessionOf: (role: Role) => Promise<StorageState>;
}

/** Collects console errors, uncaught exceptions and violations of the content security policy. */
class BrowserErrors {
  private readonly found: string[] = [];
  private readonly expected: RegExp[] = [];

  /** Accepts errors that match, such as the one Chrome logs for each refused request. */
  expect(pattern: RegExp) {
    this.expected.push(pattern);
  }

  async watch(context: BrowserContext) {
    context.on("console", (message) => {
      if (message.type() === "error") {
        this.found.push(`${message.text()} (${message.location().url})`);
      }
    });
    context.on("weberror", (error) => {
      this.found.push(String(error.error()));
    });
    await context.exposeFunction("reportPolicyViolation", (violation: string) => {
      this.found.push(violation);
    });
    await context.addInitScript(() => {
      document.addEventListener("securitypolicyviolation", (event) => {
        const { reportPolicyViolation } = window as unknown as { reportPolicyViolation: (violation: string) => void };
        reportPolicyViolation(`Content security policy: ${event.violatedDirective} blocked ${event.blockedURI}`);
      });
    });
  }

  unexpected(): string[] {
    return this.found.filter((error) => !this.expected.some((pattern) => pattern.test(error)));
  }
}

export const test = base.extend<Options & Fixtures, WorkerFixtures>({
  role: [undefined, { option: true }],

  belowPath: [
    async ({ browser, playwright }, use) => {
      await stayBelow(browser, playwright);
      await use(undefined);
    },
    { scope: "worker", auto: true },
  ],

  sessionOf: [
    async ({ playwright, belowPath: _ }, use) => {
      const sessions = new Map<Role, Promise<StorageState>>();
      const start = async (role: Role) => {
        const request = await playwright.request.newContext({ baseURL: url, storageState: signedOut });
        await signIn(request, accounts[role]);
        const state = await request.storageState();
        await request.dispose();
        return state;
      };
      await use((role) => {
        const session = sessions.get(role) ?? start(role);
        sessions.set(role, session);
        return session;
      });
    },
    { scope: "worker" },
  ],

  storageState: async ({ role, sessionOf }, use) => {
    await use(role === undefined ? undefined : await sessionOf(role));
  },

  serverLog: [
    // Playwright requires the braces.
    async ({}, use, testInfo) => {
      // The clock of the container can differ a little.
      const since = new Date(Date.now() - 2000).toISOString();
      await use(undefined);
      if (testInfo.status !== testInfo.expectedStatus) {
        const { stdout, stderr } = await promisify(execFile)("docker", ["logs", "--since", since, serverContainer], {
          maxBuffer: 64 << 20,
        });
        const path = testInfo.outputPath("server.log");
        await writeFile(path, stdout + stderr);
        testInfo.attachments.push({ name: "server.log", path, contentType: "text/plain" });
      }
    },
    { auto: true },
  ],

  // Uses serverLog so that errors found here also save the log.
  browserErrors: async ({ serverLog: _ }, use) => {
    await use(new BrowserErrors());
  },

  library: async ({ playwright, sessionOf }, use) => {
    const request = await playwright.request.newContext({
      baseURL: url,
      storageState: await sessionOf("administrator"),
    });
    await use(new Library(request));
    await request.dispose();
  },

  context: async ({ context, browserErrors }, use) => {
    await browserErrors.watch(context);
    watchPath(context);
    await use(context);
    // Before the context closes, so that a failure here also keeps the trace.
    expect(browserErrors.unexpected(), "errors in the browser").toEqual([]);
    expect(takeStrayed(), "requests outside of the path of Plotgres").toEqual([]);
  },
});

/** Starts a session of its own, for tests that end or change it. */
export async function signIn(request: APIRequestContext, { email, password }: Account) {
  const response = await request.post("/api/session", { data: { email, password } });
  expect(response.status(), await response.text()).toBe(200);
}

/**
 * Saves the page as <name>-light.png and <name>-dark.png, ready for
 * scripts/publish-screenshots.sh.
 *
 * For a picture of the whole page, Chrome makes the window one pixel large for a moment. The app then changes
 * to its layout for phones and back, which closes an open list. So a test that goes on with one needs
 * fullPage: false.
 */
export async function screenshot(page: Page, name: string, { fullPage = true }: { fullPage?: boolean } = {}) {
  if (!/^[a-z0-9-]+$/.test(name)) {
    throw new Error(`Use only lowercase letters, digits and hyphens in the screenshot name "${name}"`);
  }
  const dark = await page.evaluate(() => matchMedia("(prefers-color-scheme: dark)").matches);
  for (const colorScheme of ["light", "dark"] as const) {
    await page.emulateMedia({ colorScheme });
    await page.screenshot({
      path: `test-results/${prefix}/screenshots/${name}-${colorScheme}.png`,
      fullPage,
      animations: "disabled",
    });
  }
  await page.emulateMedia({ colorScheme: dark ? "dark" : "light" });
}
