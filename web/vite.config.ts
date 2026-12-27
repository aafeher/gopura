import ui from "@nuxt/ui/vite";
import vue from "@vitejs/plugin-vue";
import type { Plugin } from "vite";
import { defineConfig } from "vitest/config";

// The component library writes its colors into a style block at run time. src/styles/main.css has them instead,
// so the content security policy needs no exception.
function noStyleBlock(): Plugin {
  const empty = "\0no-style-block";
  return {
    name: "gopura:no-style-block",
    enforce: "pre",
    resolveId: (id) =>
      /\/@nuxt\/ui\/dist\/runtime\/plugins\/colors\.js$/.test(id)
        ? empty
        : undefined,
    load: (id) =>
      id === empty ? "export default { install() {} };" : undefined,
  };
}

export default defineConfig({
  // The component library writes its types below this folder.
  root: import.meta.dirname,
  plugins: [
    noStyleBlock(),
    vue(),
    ui({
      // Components are imported by name, so that nothing has to be generated before the type check.
      autoImport: false,
      components: false,
      // public/theme.js does it, before the first paint.
      colorMode: false,
      theme: { colors: ["primary", "success", "info", "warning", "error"] },
      icon: { clientBundle: { scan: true } },
    }),
  ],
  server: {
    // Nothing else of the repository: it can hold secrets.
    fs: { allow: [".", "../locales"] },
  },
  build: {
    // dist/ itself holds a file that keeps the folder in Git, because the Go code embeds it.
    outDir: "dist/app",
    // The content security policy allows no "data:" addresses.
    assetsInlineLimit: 0,
  },
  test: {
    // The files in e2e/ belong to Playwright.
    include: ["src/**/*.test.ts", "tests/**/*.test.ts"],
  },
});
