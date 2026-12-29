import { writeFileSync } from "node:fs";
import { join, relative } from "node:path";

import type { FullConfig, Reporter, TestCase, TestResult } from "@playwright/test/reporter";

/**
 * Writes how many seconds each file of tests takes from its machine to the file that E2E_TIMES names. CI makes parts of the same
 * length from that, see scripts/checks/parts.mjs. Several tests run at once, so each counts only for its share.
 */
export default class Times implements Reporter {
  private readonly seconds: Record<string, number> = {};
  private workers = 1;

  onBegin(config: FullConfig): void {
    this.workers = config.workers;
  }

  onTestEnd(test: TestCase, result: TestResult): void {
    const file = relative(join(import.meta.dirname, "tests"), test.location.file);
    if (file.endsWith(".spec.ts")) {
      this.seconds[file] = (this.seconds[file] ?? 0) + result.duration / 1000 / this.workers;
    }
  }

  onEnd(): void {
    writeFileSync(process.env.E2E_TIMES ?? "times.json", JSON.stringify({ browser: this.seconds }));
  }
}
