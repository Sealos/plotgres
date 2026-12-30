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
  ignorePatterns: ["test-results", "import"],
  rules: {
    ...rules,
    "eslint/no-unused-vars": ["error", { argsIgnorePattern: "^_", reportVarsOnlyUsedAsTypes: true }],
    "eslint/no-restricted-properties": [
      "error",
      { property: "waitForTimeout", message: "Wait for what the user would see, with expect." },
      { property: "locator", message: "Select by role, label or text, as a user does." },
    ],
  },
});
