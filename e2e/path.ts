/*
 * The tests write addresses as they are at the root of a host, such as /questions. With E2E_PATH=/analytics, Plotgres is
 * below that path. Playwright takes what begins with a slash for the root of the host, so this puts the path before it.
 *
 * It also notes what pages ask for on the host of Plotgres that is not below the path, which would be a mistake of the app.
 */
import type { APIRequest, APIRequestContext, Browser, BrowserContext, Frame } from "@playwright/test";

import { path, url } from "./environment.ts";

const { origin } = new URL(url);
/** Leaves an address as it is that a test read on a page. */
const below = (address: string) =>
  address.startsWith("/") && !address.startsWith(`${path}/`) ? path + address : address;

/** What pages asked for outside of the path since the last test. */
let strayed: string[] = [];

function watch(context: BrowserContext) {
  context.on("request", (request) => {
    const asked = new URL(request.url());
    // A link to the path without the slash is right, and the server redirects it.
    if (asked.origin === origin && asked.pathname !== path && !asked.pathname.startsWith(`${path}/`)) {
      strayed.push(`${request.method()} ${asked.pathname}`);
    }
  });
}

/** Call it in each test for its own context, because the browser makes that one before `stayBelow` can see it. */
export const watchPath = (context: BrowserContext) => {
  if (path !== "") {
    watch(context);
  }
};

export function takeStrayed(): string[] {
  const found = strayed;
  strayed = [];
  return found;
}

/** Changes the classes of Playwright in this worker, so that it holds for every page and context that a test makes. */
export async function stayBelow(browser: Browser, { request: requestsOfTests }: { request: APIRequest }) {
  if (path === "") {
    return;
  }
  const context = await browser.newContext();
  const page = await context.newPage();
  const request = await requestsOfTests.newContext();
  const frames = Object.getPrototypeOf(page.mainFrame()) as Frame;
  const { goto } = frames; // oxlint-disable-line typescript/unbound-method
  frames.goto = function (address, options) {
    return goto.call(this, below(address), options);
  };
  const requests = Object.getPrototypeOf(request) as APIRequestContext;
  const { fetch } = requests; // oxlint-disable-line typescript/unbound-method
  // The others, such as get, call it.
  requests.fetch = function (
    this: APIRequestContext,
    address: Parameters<typeof fetch>[0],
    options: Parameters<typeof fetch>[1],
  ) {
    return fetch.call(this, typeof address === "string" ? below(address) : address, options);
  } as typeof fetch;
  const browsers = Object.getPrototypeOf(browser) as Browser;
  const { newContext } = browsers; // oxlint-disable-line typescript/unbound-method
  browsers.newContext = async function (options) {
    const made = await newContext.call(this, options);
    watch(made);
    return made;
  };
  await Promise.all([context.close(), request.dispose()]);
}
