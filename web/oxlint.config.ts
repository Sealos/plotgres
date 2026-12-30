import { defineConfig } from "oxlint";

import { rules } from "./oxlint.rules.js";

export default defineConfig({
  options: {
    typeAware: true,
    denyWarnings: true,
    reportUnusedDisableDirectives: "error",
    respectEslintDisableDirectives: false,
  },
  // Only the rules below, so that a new version of oxlint brings no others.
  categories: { correctness: "off" },
  plugins: ["typescript", "react"],
  jsPlugins: ["./layers.js"],
  ignorePatterns: ["dist", "demo/dist", "demo/generated"],
  rules: {
    ...rules,
    "react/error-boundaries": "error",
    "react/exhaustive-deps": "error",
    "react/globals": "error",
    "react/immutability": "error",
    "react/incompatible-library": "error",
    "react/preserve-manual-memoization": "error",
    "react/purity": "error",
    "react/refs": "error",
    "react/rules-of-hooks": "error",
    "react/set-state-in-effect": "error",
    "react/set-state-in-render": "error",
    "react/static-components": "error",
    "react/unsupported-syntax": "error",
    "react/use-memo": "error",
  },
  overrides: [{ files: ["src/**"], excludeFiles: ["**/*.test.{ts,tsx}"], rules: { "layers/imports": "error" } }],
});
