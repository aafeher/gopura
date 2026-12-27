import { ESLint } from "eslint";
import { expect, test } from "vitest";

// Proves that the linter refuses what docs/design.md and docs/security.md forbid.
const eslint = new ESLint({ cwd: new URL("..", import.meta.url).pathname });

async function rules(
  template: string,
  script = "",
): Promise<(string | null)[]> {
  const code = `<script setup lang="ts">\n${script}\n</script>\n\n<template>\n  ${template}\n</template>\n`;
  const [result] = await eslint.lintText(code, { filePath: "src/App.vue" });
  return (result?.messages ?? []).map((message) => message.ruleId);
}

const open = "const open = Math.random() > 0.5;";
test.each([
  ['<p class="ms-2 text-13 data-[state=open]:bg-raised" />', ""],
  [
    "<p :ui=\"{ label: 'font-medium', title: open ? 'text-fg' : '' }\" />",
    open,
  ],
  ["<p />", 'defineExpose({ ui: { title: "text-fg" } });'],
  ["<p>{{ open ?? '–' }} {{ `${open} / ${open}` }}</p>", open],
  [
    "<p :class=\"open ? 'ms-4' : 'text-start'\" />",
    "const open = Math.random() > 0.5;",
  ],
])(
  "accepted: %s",
  async (template, script) => {
    expect(await rules(template, script)).toEqual([]);
  },
  30_000,
);

test.each([
  ['<p class="ml-2" />', ""],
  ["<p>Home</p>", ""],
  ['<p>{{ open ? `Home ${open}` : "" }}</p>', open],
  ["<p>{{ open ? (open ? 'Home' : 'Away') : '' }}</p>", open],
  ["<p>{{ 'Home' as string }}</p>", ""],
  ["<p v-bind=\"{ 'aria-label': 'Home' }\" />", ""],
  ['<p ariaLabel="Home" />', ""],
  ['<p title="Home" />', ""],
  ['<p aria-label="Home" />', ""],
  ["<p>{{ 'Home' }}</p>", ""],
  ["<p>{{ open ? 'Home' : '' }}</p>", open],
  ["<p>{{ `Home ${open}` }}</p>", open],
  ["<p :title=\"open ? 'Home' : undefined\" />", open],
  ["<p :title=\"'Home ' + open\" />", open],
  ["<p :items=\"[{ label: 'Home' }]\" />", ""],
  ["<p />", 'const items = [{ label: "Home" }];'],
  ["<p />", 'document.title = "Home";'],
  ['<p class="hover:-right-1" />', ""],
  ['<p class="!ml-2" />', ""],
  ['<p class="rounded-tl-card" />', ""],
  ['<p class="float-left" />', ""],
  ['<p class="bg-[#fff]" />', ""],
  ['<p class="bg-(--other)" />', ""],
  ['<p class="[color:red]" />', ""],
  ["<p :class=\"open ? 'ml-4' : ''\" />", open],
  ["<p :class=\"[open && 'text-[13px]']\" />", open],
  ["<p :class=\"{ 'right-0': open }\" />", open],
  ['<p :class="`pl-2 ${open}`" />', open],
  ["<p :ui=\"{ base: 'ml-2 bg-[#fff]' }\" />", ""],
  ['<p style="color: red" />', ""],
  ["<p :style=\"{ color: 'red' }\" />", ""],
  ['<svg fill="#ff0000" />', ""],
  ['<p v-html="text" />', 'const text = "a";'],
  ['<p :innerHTML="text" />', 'const text = "a";'],
  ['<p :inner-html="text" />', 'const text = "a";'],
  ["<p />", 'document.body.innerHTML = "a";'],
  ["<p />", 'void fetch("/api");'],
  ["<p />", 'void window.fetch("/api");'],
  ["<p />", 'void globalThis.fetch("/api");'],
  ["<p />", "new XMLHttpRequest();"],
  ["<p />", 'void import("openapi-fetch");'],
])(
  "refused: %s %s",
  async (template, script) => {
    const found = await rules(template, script);
    expect(
      found.filter(
        (rule) =>
          rule?.includes("no-restricted") ||
          rule === "vue/no-v-html" ||
          rule === "vue/no-bare-strings-in-template",
      ),
    ).not.toEqual([]);
  },
  30_000,
);

test("a style block in a component is refused", async () => {
  const code =
    "<template>\n  <p />\n</template>\n\n<style>\np {\n  color: red;\n}\n</style>\n";
  const [result] = await eslint.lintText(code, { filePath: "src/App.vue" });
  expect(result?.messages.map((message) => message.ruleId)).toContain(
    "vue/no-restricted-block",
  );
}, 30_000);
