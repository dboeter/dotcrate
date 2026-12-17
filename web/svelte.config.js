import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";

export default {
  preprocess: vitePreprocess(),
  compilerOptions: {
    // Styles go into the CSS file, never into an inline <style>: the
    // content security policy allows no inline style.
    css: "external",
  },
};
