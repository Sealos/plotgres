import { defineConfig } from "oxlint";

import { rules } from "../web/oxlint.rules.js";

export default defineConfig({
  options: {
    typeAware: true,
    denyWarnings: true,
    reportUnusedDisableDirectives: "error",
    respectEslintDisableDirectives: false,
  },
  // Only the rules below, so that a new version of oxlint brings no others.
  categories: { correctness: "off" },
  plugins: ["typescript"],
  ignorePatterns: ["**/lib", "test/apps", "test/large"],
  rules,
  // node:test collects its tests by itself, and what waits for them is the runner.
  overrides: [{ files: ["**/test/**"], rules: { "typescript/no-floating-promises": "off" } }],
});
