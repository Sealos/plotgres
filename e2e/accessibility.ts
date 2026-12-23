import type { Page } from "@playwright/test";
import axe, { type AxeResults } from "axe-core";

import { expect } from "./fixtures.ts";

const sizes = { desktop: { width: 1280, height: 800 }, phone: { width: 390, height: 844 } };
/** WCAG 2.2 A and AA, and what axe recommends beyond. */
const tags = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa", "best-practice"];

/**
 * Looks for problems that a program can find, on a desktop and on a phone, in light and dark. `ready` waits for
 * what the screen has once it is complete, and runs for each size.
 */
export async function expectAccessible(page: Page, ready: () => Promise<void>) {
  const before = page.viewportSize();
  for (const [size, viewport] of Object.entries(sizes)) {
    await page.setViewportSize(viewport);
    await ready();
    for (const colorScheme of ["light", "dark"] as const) {
      await page.emulateMedia({ colorScheme });
      // Again if there is something, because a chart takes a moment to follow the size. Soft, so that one run
      // finds what is wrong on all screens of a test.
      await expect.configure({ soft: true }).poll(() => problems(page), { message: `accessibility on a ${size}, ${colorScheme}` }).toEqual([]);
    }
  }
  await page.emulateMedia({ colorScheme: null });
  if (before !== null) {
    await page.setViewportSize(before);
  }
}

async function problems(page: Page): Promise<string[]> {
  return (await violations(page)).flatMap(({ id, nodes }) =>
    nodes.map(({ target, failureSummary = "" }) => `${id} at ${target.flat().join(" ")}: ${failureSummary}`));
}

async function violations(page: Page): Promise<AxeResults["violations"]> {
  if (!(await page.evaluate(() => "axe" in window))) {
    await page.evaluate(axe.source);
  }
  return page.evaluate(async (values) => {
    // Colours that still change would be measured in between.
    await new Promise((resolve) => { requestAnimationFrame(() => { requestAnimationFrame(resolve); }); });
    for (const animation of document.getAnimations()) {
      if (animation.effect?.getComputedTiming().iterations !== Infinity) {
        animation.finish();
      }
    }
    const { axe: checker } = window as unknown as { axe: typeof axe };
    return (await checker.run(document, { runOnly: { type: "tag", values }, resultTypes: ["violations"] })).violations;
  }, tags);
}
