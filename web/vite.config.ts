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

// The component library uses a quarter of the color, which is hard to see.
const focusRing =
  "focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent";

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
      // The defaults of the component library, adjusted to docs/design.md.
      ui: {
        button: {
          variants: { size: { md: { base: "h-10 px-4" } } },
          compoundVariants: [
            {
              color: "primary",
              variant: "solid",
              class: "hover:bg-accent-hover active:bg-accent-hover",
            },
            { class: focusRing },
          ],
        },
        // Long texts wrap instead of being cut.
        commandPalette: {
          slots: { itemLabel: "whitespace-normal" },
          variants: {
            active: {
              false: {
                item: "data-highlighted:not-data-disabled:before:bg-raised-hover",
              },
            },
          },
        },
        dropdownMenu: {
          slots: {
            item: "min-h-10 items-center",
            label: "min-h-10",
            itemLabel: "whitespace-normal",
          },
          variants: {
            active: {
              false: { item: "data-highlighted:before:bg-raised-hover" },
            },
          },
        },
        input: {
          slots: { base: "bg-field" },
          variants: { size: { md: { base: "h-10" } } },
          // The library shows a thin line instead.
          compoundVariants: [{ class: { base: focusRing } }],
        },
        kbd: {
          base: "font-mono normal-case",
          variants: { size: { md: "text-11" } },
        },
        modal: {
          // The close button needs its place, and the page behind must be darker than the dialog.
          slots: { header: "pe-16 sm:pe-16" },
          variants: {
            overlay: { true: { overlay: "bg-canvas/75" } },
            transition: {
              true: {
                overlay:
                  "data-[state=open]:animate-[fade-in_150ms_ease-out] data-[state=closed]:animate-[fade-out_100ms_ease-out]",
                content:
                  "data-[state=open]:animate-[fade-in_150ms_ease-out] data-[state=closed]:animate-[fade-out_100ms_ease-out]",
              },
            },
          },
        },
        toaster: {
          // Above the bar of a phone.
          slots: { viewport: "max-rail:bottom-18" },
        },
        // Rows of 40 px that react to a tap.
        radioGroup: {
          slots: { item: "items-center", label: "py-2.5" },
          compoundVariants: [{ class: { base: focusRing } }],
        },
        select: {
          slots: {
            base: "bg-field",
            item: "min-h-10 items-center",
            itemLabel: "whitespace-normal wrap-anywhere",
          },
          variants: { size: { md: { base: "h-10" } } },
          compoundVariants: [{ class: { base: focusRing } }],
        },
        selectMenu: {
          slots: {
            base: "bg-field",
            item: "min-h-10 items-center",
            itemLabel: "whitespace-normal wrap-anywhere",
            input: "border-line",
          },
          variants: { size: { md: { base: "h-10" } } },
          compoundVariants: [{ class: { base: focusRing } }],
        },
        switch: {
          slots: { thumb: "shadow-none" },
          compoundVariants: [{ class: { base: focusRing } }],
        },
        textarea: {
          slots: { base: "bg-field" },
          compoundVariants: [{ class: { base: focusRing } }],
        },
        tooltip: { slots: { content: "h-8 gap-2" } },
      },
      icon: {
        // By default TypeScript files are not searched.
        clientBundle: { scan: { globInclude: ["src/**/*.{vue,ts}"] } },
      },
    }),
  ],
  server: {
    // "mise run dev" sets the port. The host name stays, because the portal compares it with the origin.
    proxy: process.env.PORTAL_PORT
      ? {
          "^/api(/|$)": {
            target: `http://127.0.0.1:${process.env.PORTAL_PORT}`,
            changeOrigin: false,
          },
        }
      : undefined,
    // Nothing else of the repository: it can hold secrets.
    fs: { allow: [".", "../locales"] },
  },
  build: {
    // dist/ itself holds a file that keeps the folder in Git, because the Go code embeds it.
    outDir: "dist/app",
    // scripts/licenses makes a page of it.
    license: { fileName: "licenses.json" },
    // The content security policy allows no "data:" addresses.
    assetsInlineLimit: 0,
  },
  test: {
    // The files in e2e/ belong to Playwright.
    include: ["src/**/*.test.ts", "tests/**/*.test.ts"],
  },
});
