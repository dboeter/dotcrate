import { svelte } from "@sveltejs/vite-plugin-svelte";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

// Svelte's list of whitespace holds a literal U+FEFF, which nobody can see
// in the committed build. Its escape means the same inside a string.
const visibleBOM: Plugin = {
  name: "visible-bom",
  generateBundle(_, bundle) {
    for (const file of Object.values(bundle)) {
      if (file.type === "chunk") file.code = file.code.replaceAll("\uFEFF", "\\uFEFF");
    }
  },
};

// The build goes into internal/ui/dist, which is committed and embedded
// in dotcrate-ui (ADR 0013). It must be reproducible:
// file names carry content hashes only, and nothing records the time.
export default defineConfig({
  plugins: [svelte(), visibleBOM],
  base: "/",
  build: {
    outDir: "../internal/ui/dist",
    // the folder is outside web/, so Vite empties it only when asked
    emptyOutDir: true,
    // an inlined asset is a data: URI, which the content security
    // policy blocks
    assetsInlineLimit: 0,
    // the polyfill is not needed by the browsers dotcrate-ui supports
    modulePreload: { polyfill: false },
    sourcemap: false,
    // the licences of the npm packages in the bundle, for release/notices
    license: { fileName: "licenses.md" },
  },
  test: {
    include: ["tests/**/*.test.ts"],
    environment: "node",
  },
});
