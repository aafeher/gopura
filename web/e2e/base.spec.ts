import AxeBuilder from "@axe-core/playwright";

import { expect, test } from "./test";

test("the page appears with our icon and fonts", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Home" })).toBeVisible();
  await expect(page.locator("nav svg path").first()).toBeAttached();
  const loaded = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts]
      .filter((font) => font.status === "loaded")
      .map((font) => font.family);
  });
  expect(loaded).toContain("Inter Variable");
  const known = await page.evaluate(() =>
    [...document.fonts].map((font) => font.family),
  );
  expect(known).toContain("JetBrains Mono Variable");
});

const backgrounds = { dark: "rgb(10, 12, 15)", light: "rgb(244, 246, 248)" };

for (const system of ["dark", "light"] as const) {
  for (const chosen of ["dark", "light", "system", undefined] as const) {
    test(`the theme is right from the first paint: system ${system}, chosen ${chosen ?? "nothing"}`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme: system });
      if (chosen)
        await page.addInitScript((theme) => {
          localStorage.setItem("theme", theme);
        }, chosen);
      // Without the application only theme.js and the styles are left.
      await page.route("**/assets/*.js", (route) =>
        route.fulfill({ contentType: "text/javascript", body: "" }),
      );
      await page.goto("/");
      const expected =
        chosen === "dark" || chosen === "light" ? chosen : system;
      await expect(page.locator("html")).toHaveCSS(
        "background-color",
        backgrounds[expected],
      );
      await expect(page.locator("html")).toHaveCSS("color-scheme", expected);
    });
  }
}

test("the theme follows the system while the page is open", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/");
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(page.locator("html")).toHaveCSS(
    "background-color",
    backgrounds.dark,
  );
});

const purposes = {
  "en-US": /^Here you will see/,
  "hu-HU": /^Itt látod majd/,
};

for (const [locale, purpose] of Object.entries(purposes)) {
  test.describe(locale, () => {
    test.use({ locale });

    test("the page speaks the language of the browser", async ({ page }) => {
      await page.goto("/");
      await expect(page.getByText(purpose)).toBeVisible();
      await expect(page.locator("html")).toHaveAttribute(
        "lang",
        locale.slice(0, 2),
      );
    });

    for (const colorScheme of ["dark", "light"] as const) {
      test(`no accessibility violation: ${colorScheme}`, async ({ page }) => {
        await page.emulateMedia({ colorScheme });
        await page.goto("/");
        await expect(page.getByText(purpose)).toBeVisible();
        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations).toEqual([]);
      });
    }
  });
}

test("the chosen language comes before the one of the browser", async ({
  page,
}) => {
  await page.addInitScript(() => {
    localStorage.setItem("language", "hu");
  });
  await page.goto("/");
  await expect(page.getByText(purposes["hu-HU"])).toBeVisible();
});
