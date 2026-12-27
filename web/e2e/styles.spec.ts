import { readFileSync } from "node:fs";

import { build } from "vite";

import { expect, test } from "./test";

const tokens = [
  "canvas",
  "rail",
  "surface",
  "raised",
  "raised-hover",
  "field",
  "line",
  "line-strong",
  "line-control",
  "fg",
  "fg-secondary",
  "muted",
  "subtle",
  "faint",
  "accent",
  "accent-hover",
  "on-accent",
  "success",
  "warning",
  "danger",
  "info",
];
// The names of the component library, with the token that each of them must show.
const library = {
  primary: "accent",
  error: "danger",
  success: "success",
  warning: "warning",
  info: "info",
};

let styles = "";

test.beforeAll(async () => {
  // The real style sheet, with every class of this test.
  const classes = [
    ...tokens.map((name) => `text-${name}`),
    ...Object.keys(library).flatMap((name) => [`bg-${name}`, `text-${name}`]),
    "shadow-lg",
    "text-xl",
  ];
  const result = await build({
    configFile: "vite.config.ts",
    logLevel: "silent",
    build: { write: false },
    plugins: [
      {
        name: "classes-of-the-test",
        enforce: "pre",
        load: (id) =>
          id.endsWith("/src/styles/main.css")
            ? `${readFileSync(id, "utf8")}\n@source inline("${classes.join(" ")}");`
            : undefined,
      },
    ],
  });
  const outputs = [result]
    .flat()
    .flatMap((part) => ("output" in part ? part.output : []));
  for (const file of outputs) {
    if (file.type === "asset" && file.fileName.endsWith(".css"))
      styles += String(file.source);
  }
});

for (const theme of ["dark", "light"] as const) {
  test(`every class shows the color of its token: ${theme}`, async ({
    page,
  }) => {
    await page.setContent(
      `<html class="${theme}"><style>${styles}</style><body></body></html>`,
    );
    const found = await page.evaluate(
      ({ tokens, library }) => {
        const show = (
          className: string,
          property: "color" | "backgroundColor",
          token: string,
        ) => {
          const [shown, expected] = [
            document.createElement("p"),
            document.createElement("p"),
          ];
          shown.className = className;
          expected.style[property] = `var(--${token})`;
          document.body.append(shown, expected);
          return [
            className,
            getComputedStyle(shown)[property],
            getComputedStyle(expected)[property],
          ] as const;
        };
        return [
          ...tokens.map((name) => show(`text-${name}`, "color", name)),
          ...Object.entries(library).flatMap(([name, token]) => [
            show(`text-${name}`, "color", token),
            show(`bg-${name}`, "backgroundColor", token),
          ]),
        ];
      },
      { tokens, library },
    );
    for (const [className, shown, expected] of found)
      expect(shown, className).toBe(expected);
    expect(new Set(found.map(([, shown]) => shown)).size).toBeGreaterThan(15);
  });
}

test("menus and dialogs have a shadow, and large titles a size", async ({
  page,
}) => {
  await page.setContent(
    `<style>${styles}</style><p class="shadow-lg text-xl">.</p>`,
  );
  await expect(page.locator("p")).not.toHaveCSS("box-shadow", "none");
  await expect(page.locator("p")).toHaveCSS("font-size", "22px");
});
