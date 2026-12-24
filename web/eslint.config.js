import js from "@eslint/js";
import svelte from "eslint-plugin-svelte";
import globals from "globals";
import ts from "typescript-eslint";

export default ts.config(
  { ignores: ["node_modules/", "test-results/", "playwright-report/", "src/api/golden/"] },
  js.configs.recommended,
  ...ts.configs.recommended,
  ...svelte.configs.recommended,
  {
    languageOptions: { globals: { ...globals.browser, ...globals.node } },
  },
  {
    files: ["**/*.svelte", "**/*.svelte.ts"],
    languageOptions: { parserOptions: { parser: ts.parser } },
  },
  {
    rules: {
      // Text from components and remotes is shown only as text (gui.md, Frontend).
      "svelte/no-at-html-tags": "error",
      // The same limit as gocyclo in ../.golangci.yml.
      complexity: ["error", 20],
    },
  },
);
