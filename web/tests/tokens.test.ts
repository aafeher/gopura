import { readFileSync } from "node:fs";

import { describe, expect, test } from "vitest";

const read = (path: string) =>
  readFileSync(new URL(path, import.meta.url), "utf8");

type Colors = Record<string, string>;

const documented: Record<"dark" | "light", Colors> = { dark: {}, light: {} };
for (const [, name, dark, light] of read("../../docs/design.md").matchAll(
  /^\| `([\w-]+)` +\| `(#\w{6})` \| `(#\w{6})` \|/gm,
)) {
  if (name && dark && light) {
    documented.dark[name] = dark.toLowerCase();
    documented.light[name] = light.toLowerCase();
  }
}

function defined(selector: string): Colors {
  const css = read("../src/styles/tokens.css");
  const block = css.slice(css.indexOf(`${selector} {`)).split("}")[0] ?? "";
  const colors: Colors = {};
  for (const [, name, color] of block.matchAll(/--([\w-]+): (#\w{6});/g)) {
    if (name && color) colors[name] = color;
  }
  return colors;
}

function luminance(color: string): number {
  const [r = 0, g = 0, b = 0] = [1, 3, 5].map((start) => {
    const part = parseInt(color.slice(start, start + 2), 16) / 255;
    return part <= 0.04045 ? part / 12.92 : ((part + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [low = 0, high = 0] = [luminance(a), luminance(b)].sort(
    (x, y) => x - y,
  );
  return (high + 0.05) / (low + 0.05);
}

const everywhere = [
  "canvas",
  "rail",
  "surface",
  "raised",
  "raised-hover",
  "field",
];
const states = ["accent", "success", "warning", "danger", "info"];

const pairs: [text: string, backgrounds: string[], minimum: number][] = [
  ...["fg", "fg-secondary", "muted", "subtle"].map(
    (text): [string, string[], number] => [text, everywhere, 4.5],
  ),
  ["faint", ["surface", "canvas"], 4.5],
  ...states.map((text): [string, string[], number] => [text, everywhere, 4.5]),
  ["on-accent", ["accent", "accent-hover"], 4.5],
  ["line-control", ["canvas", "surface", "field"], 3],
];

test("the theme is set before anything is painted", () => {
  // With "defer", "async" or "type" the page would appear in the wrong theme first.
  expect(read("../index.html")).toMatch(
    /<head>[^]*<script src="\/theme\.js"><\/script>[^]*<\/head>/,
  );
});

test("black on white has the known contrast", () => {
  expect(contrast("#000000", "#ffffff")).toBeCloseTo(21);
  expect(contrast("#767676", "#ffffff")).toBeCloseTo(4.54, 2);
});

describe.each([
  ["dark", ".dark"],
  ["light", ".light"],
] as const)("%s", (theme, selector) => {
  const colors = defined(selector);

  test("the colors are the documented ones", () => {
    expect(Object.keys(colors)).toHaveLength(21);
    expect(colors).toEqual(documented[theme]);
  });

  test.each(pairs)("%s can be read on %j", (text, backgrounds, minimum) => {
    for (const background of backgrounds) {
      expect(
        contrast(colors[text] ?? "", colors[background] ?? ""),
        background,
      ).toBeGreaterThanOrEqual(minimum);
    }
  });
});
