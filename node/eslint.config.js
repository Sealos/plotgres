import { defineConfig } from "eslint/config";
import tseslint from "typescript-eslint";

export default defineConfig(
  { ignores: ["**/lib", "test/apps", "test/large"] },
  tseslint.configs.strictTypeChecked,
  tseslint.configs.stylisticTypeChecked,
  { languageOptions: { parserOptions: { projectService: true } } },
  // node:test collects its tests by itself, and what waits for them is the runner.
  { files: ["**/test/**"], rules: { "@typescript-eslint/no-floating-promises": "off" } },
);
