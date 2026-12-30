import { writeFile } from "node:fs/promises";

import { type Page, test } from "@playwright/test";

import { type PdfPage, readPdf, squeezed } from "./pdf.ts";

/** Notes each time that the page asks for the dialog of the browser, which a test cannot use. */
export async function watchPrinting(page: Page) {
  await page.addInitScript(() => {
    const counted = window as unknown as { printed: number };
    counted.printed = 0;
    window.print = () => {
      counted.printed += 1;
    };
  });
}

export const timesPrinted = (page: Page) => page.evaluate(() => (window as unknown as { printed: number }).printed);

/** What Chromium saves once the page has asked for its dialog. */
export async function savedPdf(page: Page, options: Parameters<Page["pdf"]>[0] = {}): Promise<PdfPage[]> {
  const file = await page.pdf({
    format: "A4",
    printBackground: true,
    preferCSSPageSize: false,
    margin: { top: "12mm", right: "12mm", bottom: "12mm", left: "12mm" },
    ...options,
  });
  const path = test.info().outputPath("print.pdf");
  await writeFile(path, file);
  await test.info().attach("print.pdf", { path, contentType: "application/pdf" });
  return readPdf(file);
}

/** The texts of all pages. */
export const allText = (pages: readonly PdfPage[]) => pages.map(({ text }) => text).join("");
/** The number of the page with a text, from 0. */
export const pageOf = (pages: readonly PdfPage[], text: string) =>
  pages.findIndex((page) => page.text.includes(squeezed(text)));
