import { defineConfig } from "eslint/config";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

import { layerRules } from "./layers.js";

export default defineConfig(
  { ignores: ["dist", "demo/dist", "demo/generated"] },
  tseslint.configs.strictTypeChecked,
  tseslint.configs.stylisticTypeChecked,
  reactHooks.configs.flat.recommended,
  ...layerRules,
  { languageOptions: { parserOptions: { projectService: true } } },
);
