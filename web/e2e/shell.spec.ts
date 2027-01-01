import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import { administratorSession } from "./people";
import { expect, settled, test } from "./test";

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
/** The title inside of the navigation. The page that is shown until then has one too, but does not know any keys. */
const h1 = (page: Page) => page.locator("#content h1");
const palette = (page: Page) =>
  page.getByRole("dialog", { name: "Search and commands" });
const list = (page: Page) =>
  page.getByRole("dialog", { name: "Keyboard shortcuts" });

test("the navigation changes the page, the title and the focus", async ({
  page,
}) => {
  await page.goto("/");
  await expect(page).toHaveTitle("Home – Gopura");
  const home = nav(page).getByRole("link", { name: "Home" });
  const settings = nav(page).getByRole("link", { name: "Settings" });
  await expect(home).toHaveAttribute("aria-current", "page");
  await settings.click();
  await expect(page).toHaveURL("/settings");
  await expect(page).toHaveTitle("Settings – Gopura");
  await expect(settings).toHaveAttribute("aria-current", "page");
  await expect(home).not.toHaveAttribute("aria-current");
  await expect(h1(page)).toBeFocused();
});

test("an unknown address leads back home", async ({ page }) => {
  await page.goto("/no/such/page");
  await expect(h1(page)).toHaveText("Page not found");
  await page.getByRole("link", { name: "Go to the home page" }).click();
  await expect(page).toHaveURL("/");
});

test("the keyboard alone reaches the content and every entry", async ({
  page,
}) => {
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("Tab");
  await expect(
    page.getByRole("link", { name: "Skip to the content" }),
  ).toBeFocused();
  await expect(
    page.getByRole("link", { name: "Skip to the content" }),
  ).toBeInViewport();
  for (const name of [
    "Home",
    "Request access",
    "My access",
    "Approvals",
    "Reviews",
    "Tasks",
    "Search and commands",
    /theme/,
    "Settings",
  ]) {
    await page.keyboard.press("Tab");
    const entry = nav(page).locator(":focus");
    await expect(entry).toHaveAccessibleName(name);
    await expect(entry).toHaveCSS("outline-width", "2px");
    await expect(
      page.getByRole("tooltip").filter({ hasText: name }),
    ).toBeAttached();
  }
  await page.keyboard.press("Shift+Tab");
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect(page.locator("main")).toBeFocused();
});

test("the command palette is used with the keyboard", async ({ page }) => {
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("Control+k");
  await expect(
    palette(page).getByPlaceholder("Search for a page or an action"),
  ).toBeFocused();
  await page.keyboard.type("settin");
  await page.keyboard.press("Enter");
  await expect(palette(page)).toBeHidden();
  await expect(page).toHaveURL("/settings");
  await expect(h1(page)).toBeFocused();
});

test("closing the palette gives the focus back", async ({ page }) => {
  await page.goto("/");
  const button = nav(page).getByRole("button", { name: "Search and commands" });
  await button.click();
  await expect(palette(page)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(palette(page)).toBeHidden();
  await expect(button).toBeFocused();
});

test("the palette opens the list of shortcuts", async ({ page }) => {
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.keyboard.type("keyboard");
  await page.keyboard.press("Enter");
  await expect(list(page)).toBeVisible();
  await expect(palette(page)).toBeHidden();
  await expect(list(page).getByText("Ctrl", { exact: true })).toBeVisible();
});

test("single keys work, but not while typing and not if switched off", async ({
  page,
}) => {
  await page.goto("/settings");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("?");
  await expect(list(page)).toBeVisible();
  await expect(list(page).getByText("Go to the home page")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(list(page)).toBeHidden();

  await page.keyboard.press("Control+k");
  await page.keyboard.type("gh?");
  await expect(page).toHaveURL("/settings");
  await expect(list(page)).toBeHidden();
  await page.keyboard.press("Escape");
  await expect(palette(page)).toBeHidden();

  const single = page.getByRole("switch");
  await expect(single).toBeChecked();
  await single.click();
  await page.keyboard.type("gh?");
  await expect(page).toHaveURL("/settings");
  await expect(list(page)).toBeHidden();
  await page.reload();
  await expect(single).not.toBeChecked();
  await single.click();
  await page.keyboard.type("gh");
  await expect(page).toHaveURL("/");
});

test("the theme changes at once, in other tabs too, and is remembered", async ({
  page,
  context,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/settings");
  const other = await context.newPage();
  await other.emulateMedia({ colorScheme: "light" });
  await other.goto("/settings");
  const dark = (tab: Page) =>
    expect(tab.locator("html")).toHaveCSS("color-scheme", "dark");
  const light = (tab: Page) =>
    expect(tab.locator("html")).toHaveCSS("color-scheme", "light");

  await light(page);
  await page.getByRole("radio", { name: "Dark" }).click();
  await dark(page);
  await dark(other);
  await expect(other.getByRole("radio", { name: "Dark" })).toBeChecked();
  await page.reload();
  await dark(page);
  await nav(page).getByRole("button", { name: "Use the light theme" }).click();
  await light(page);
  await expect(page.getByRole("radio", { name: "Light" })).toBeChecked();
  await page.getByRole("radio", { name: "Same as the system" }).click();
  await page.emulateMedia({ colorScheme: "dark" });
  await dark(page);
});

test("without storage a choice lasts as long as the page", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get: () => {
        throw new Error("forbidden");
      },
    });
  });
  await page.goto("/settings");
  await page.getByRole("radio", { name: "Dark" }).click();
  await expect(page.locator("html")).toHaveCSS("color-scheme", "dark");
  await page.getByRole("radio", { name: "Magyar" }).click();
  await expect(h1(page)).toHaveText("Beállítások");
});

test("the language changes at once, in other tabs too, and is remembered", async ({
  page,
  context,
}) => {
  await page.goto("/settings");
  const other = await context.newPage();
  await other.goto("/");
  await expect(h1(other)).toHaveText("Home");
  await page.getByRole("radio", { name: "Magyar" }).click();
  await expect(h1(page)).toHaveText("Beállítások");
  await expect(page).toHaveTitle("Beállítások – Gopura");
  await expect(page.locator("html")).toHaveAttribute("lang", "hu");
  await expect(h1(other)).toHaveText("Kezdőlap");
  // Also for a screen reader.
  await expect(page.getByRole("radio", { name: "Magyar" })).toBeFocused();
  for (const name of ["A böngésző nyelve", "Sötét"])
    await expect(page.getByRole("radio", { name })).toBeVisible();
  await expect(page.getByRole("switch")).toHaveAccessibleName(
    /^Billentyűparancsok/,
  );
  await page.reload();
  await expect(h1(page)).toHaveText("Beállítások");
  await page.getByRole("radio", { name: "A böngésző nyelve" }).click();
  await expect(h1(page)).toHaveText("Settings");
});

test("a lost connection is announced until it is back", async ({
  page,
  context,
  problems,
}) => {
  await page.goto("/");
  const notice = page.getByRole("status").getByText(/No connection/);
  await expect(h1(page)).toBeVisible();
  await expect(notice).toBeHidden();
  // The page may be loading something at this moment.
  problems.allow(/ERR_INTERNET_DISCONNECTED/);
  await context.setOffline(true);
  await expect(notice).toBeVisible();
  await context.setOffline(false);
  await expect(notice).toBeHidden();
});

test("with reduced motion a dialog opens and closes too", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("?");
  await expect(list(page)).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(list(page)).toBeHidden();
});

const open: Record<string, (page: Page) => Promise<void>> = {
  home: async (page) => {
    await page.goto("/");
  },
  settings: async (page) => {
    await page.goto("/settings");
  },
  "not found": async (page) => {
    await page.goto("/no/such/page");
  },
  palette: async (page) => {
    await page.goto("/");
    await expect(h1(page)).toBeVisible();
    await page.keyboard.press("Control+k");
    await expect(page.getByRole("option").first()).toBeVisible();
  },
  shortcuts: async (page) => {
    await page.goto("/");
    await expect(h1(page)).toBeVisible();
    await page.keyboard.press("?");
    await expect(page.getByRole("dialog")).toBeVisible();
  },
};

for (const [name, show] of Object.entries(open)) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`no accessibility violation: ${name}, ${colorScheme}`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
      for (const width of [1440, 390]) {
        await page.setViewportSize({ width, height: 800 });
        await show(page);
        await expect(h1(page)).toBeVisible();
        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations).toEqual([]);
      }
    });
  }

  for (const locale of ["en-US", "hu-HU"]) {
    test.describe(locale, () => {
      test.use({ locale });
      test(`texts 40% longer fit into 320 px: ${name}`, async ({ page }) => {
        await page.setViewportSize({ width: 320, height: 640 });
        await show(page);
        await expect(h1(page)).toBeVisible();
        const outside = await page.evaluate(() => {
          const walker = document.createTreeWalker(
            document.body,
            NodeFilter.SHOW_TEXT,
          );
          for (let node = walker.nextNode(); node; node = walker.nextNode()) {
            const text = node.textContent?.trim() ?? "";
            if (text && !node.parentElement?.closest("kbd"))
              node.textContent = `${text} ${"extra ".repeat(20).slice(0, Math.ceil(text.length * 0.4))}`;
          }
          return [
            ...document.querySelectorAll("body *:not(.sr-only, .sr-only *)"),
          ]
            .filter(
              (element) =>
                element.getBoundingClientRect().right > innerWidth + 1,
            )
            .map((element) => element.outerHTML.slice(0, 200));
        });
        expect(outside).toEqual([]);
      });
    });
  }
}

test("on a phone the navigation is at the bottom and covers nothing", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 500 });
  await page.goto("/settings");
  const bar = await nav(page).boundingBox();
  expect(bar?.y).toBe(500 - 56);
  const bottomOf = (id: string, scroll: () => Promise<void>) =>
    scroll().then(() =>
      page
        .locator(id)
        .evaluate((element) => element.getBoundingClientRect().bottom),
    );
  const toTheEnd = () =>
    page.evaluate(() => {
      scrollTo(0, document.documentElement.scrollHeight);
    });
  expect(await bottomOf("#keyboard", toTheEnd)).toBeLessThanOrEqual(500 - 56);
  await page.evaluate(() => {
    scrollTo(0, 0);
  });
  const toLanguage = () =>
    page.locator("#language").evaluate((element) => {
      element.scrollIntoView({ block: "end" });
    });
  expect(await bottomOf("#language", toLanguage)).toBeLessThanOrEqual(500 - 56);
});

/** Holds the Hungarian texts back until the returned function is called. */
async function holdHungarian(page: Page, body?: string) {
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => (release = resolve));
  await page.route("**/assets/hu-*.js", async (route) => {
    await released;
    if (body === undefined) await route.continue();
    else await route.fulfill({ contentType: "text/javascript", body });
  });
  return async () => {
    const answered = page.waitForResponse("**/assets/hu-*.js");
    release();
    await (await answered).finished();
    // Let the page work with the answer.
    await page.evaluate(() => new Promise((resolve) => setTimeout(resolve)));
  };
}

const stored = (page: Page) =>
  page.evaluate(() => localStorage.getItem("language"));

for (const [name, body] of [
  ["arrives late", undefined],
  ["fails late", "throw new Error();"],
] as const) {
  test(`the last language wins if an earlier one ${name}`, async ({ page }) => {
    await page.goto("/settings");
    const release = await holdHungarian(page, body);
    await page.getByRole("radio", { name: "Magyar" }).click();
    await page.getByRole("radio", { name: "English" }).click();
    await expect(page.getByRole("radio", { name: "English" })).toBeChecked();
    await release();
    await expect(page.getByRole("radio", { name: "English" })).toBeChecked();
    await expect(h1(page)).toHaveText("Settings");
    await expect(page.getByRole("alert")).toBeEmpty();
    expect(await stored(page)).toBe("en");
  });
}

test("a slow tab does not bring back an old language", async ({
  page,
  context,
}) => {
  await page.goto("/settings");
  const slow = await context.newPage();
  await slow.goto("/settings");
  const release = await holdHungarian(slow);
  // A tab that only follows must not write: the other tab may have moved on.
  await slow.evaluate(() => {
    Storage.prototype.setItem = (key) => {
      document.title = `wrote ${key}`;
    };
  });
  await page.getByRole("radio", { name: "Magyar" }).click();
  await expect(h1(page)).toHaveText("Beállítások");
  await page.getByRole("radio", { name: "English" }).click();
  await expect(h1(page)).toHaveText("Settings");
  await expect(slow.getByRole("radio", { name: "English" })).toBeChecked();
  await release();
  await expect(h1(slow)).toHaveText("Settings");
  await expect(slow.getByRole("radio", { name: "English" })).toBeChecked();
  expect(await stored(page)).toBe("en");
  await expect(slow).not.toHaveTitle(/wrote/);
});

test("another setting of another tab does not reset the theme", async ({
  page,
  context,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/settings");
  const other = await context.newPage();
  await other.goto("/settings");
  await page.evaluate(() => {
    Storage.prototype.setItem = () => {
      throw new Error("full");
    };
  });
  const background = () =>
    page.evaluate(() => getComputedStyle(document.body).backgroundColor);
  const light = await background();
  await page.getByRole("radio", { name: "Dark" }).click();
  await expect.poll(background).not.toBe(light);
  const dark = await background();
  await other.getByRole("switch").click();
  // The switch shows that the event of the other tab has arrived.
  await expect(page.getByRole("switch")).not.toBeChecked();
  expect(await background()).toBe(dark);
});

test("a language that fails in the palette is reported until another choice", async ({
  page,
}) => {
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.route("**/assets/hu-*.js", (route) =>
    route.fulfill({
      contentType: "text/javascript",
      body: "throw new Error();",
    }),
  );
  const choose = async (language: string) => {
    await page.keyboard.press("Control+k");
    await expect(palette(page)).toBeVisible();
    await page.keyboard.type(language);
    await page.keyboard.press("Enter");
    await expect(palette(page)).toBeHidden();
  };
  const notice = page.getByRole("status").getByText(/could not be loaded/);
  await choose("Magyar");
  await expect(notice).toBeVisible();
  expect(await stored(page)).toBeNull();
  await choose("English");
  await expect(notice).toBeHidden();
});

test("the focus returns through the list of shortcuts and the palette", async ({
  page,
}) => {
  await page.goto("/settings");
  const single = page.getByRole("switch");
  await single.focus();
  await page.keyboard.press("?");
  await expect(list(page)).toBeVisible();
  await settled(page);
  await page.keyboard.type("gh");
  await expect(page).toHaveURL("/settings");
  await page.keyboard.press("Control+k");
  await expect(palette(page)).toBeVisible();
  await expect(list(page)).toBeHidden();
  await settled(page);
  await page.keyboard.press("Escape");
  await expect(palette(page)).toBeHidden();
  await expect(single).toBeFocused();
});

test("a command that was overtaken does not run later", async ({ page }) => {
  await page.goto("/");
  await expect(h1(page)).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.keyboard.type("settin");
  await page.keyboard.press("Enter");
  await page.keyboard.press("Control+k");
  await expect(palette(page)).toBeVisible();
  const before = page.url();
  await page.keyboard.press("Escape");
  await expect(palette(page)).toBeHidden();
  expect(page.url()).toBe(before);
});

for (const colorScheme of ["dark", "light"] as const) {
  test(`every control shows a full focus ring: ${colorScheme}`, async ({
    page,
  }) => {
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    const accent = { dark: "rgb(45, 212, 191)", light: "rgb(15, 118, 110)" };
    const ring = async (control: ReturnType<Page["locator"]>) => {
      await control.focus();
      await expect(control).toHaveCSS("outline-width", "2px");
      await expect(control).toHaveCSS("outline-color", accent[colorScheme]);
    };
    await page.goto("/settings");
    await expect(h1(page)).toBeVisible();
    await page.keyboard.press("Tab");
    await ring(page.getByRole("radio", { checked: true }).first());
    await ring(page.getByRole("switch"));
    await page.keyboard.press("?");
    await ring(list(page).getByRole("button"));
    await page.goto("/no/such/page");
    await page.keyboard.press("Tab");
    await ring(page.getByRole("link", { name: "Go to the home page" }));
  });
}

test("only the chosen section of the settings is the current one", async ({
  page,
}) => {
  await page.goto("/settings");
  const sections = page.getByRole("navigation", { name: "Sections" });
  await expect(sections.getByRole("link")).toHaveCount(5);
  await expect(sections.locator("[aria-current]")).toHaveCount(0);
  await sections.getByRole("link", { name: "Language" }).click();
  await expect(page).toHaveURL("/settings#language");
  await expect(sections.locator("[aria-current]")).toHaveText("Language");
});

test("the settings lead to the licenses of what the portal contains", async ({
  page,
}) => {
  await page.goto("/settings");
  await page.getByRole("link", { name: "Licenses" }).click();
  await expect(page).toHaveURL("/licenses.txt");
  const text = page.locator("body");
  // Code of the interface, a font, a module of the program and Go itself.
  for (const name of ["vue-router", "inter", "pgx/v5", "Go"])
    await expect(text).toContainText(new RegExp(`^\\S*${name} v?\\d`, "m"));
});

test("letters are text in every kind of field and list", async ({ page }) => {
  await page.goto("/settings");
  await expect(h1(page)).toBeVisible();
  const fields = [
    "<input>",
    "<textarea></textarea>",
    "<select><option>x</option></select>",
    "<div contenteditable>x</div>",
    ...["menu", "listbox", "combobox"].map(
      (role) => `<div role="${role}" tabindex="0">x</div>`,
    ),
  ];
  for (const field of fields) {
    await page.evaluate((html) => {
      const box = document.createElement("div");
      box.innerHTML = html;
      document.querySelector("main")?.append(box);
      (box.firstElementChild as HTMLElement).focus();
    }, field);
    await page.keyboard.type("gh?");
    await expect(page, field).toHaveURL("/settings");
    await expect(list(page), field).toBeHidden();
  }
});

test.describe("hu-HU", () => {
  test.use({ locale: "hu-HU" });
  test("the palette finds words without their accents", async ({ page }) => {
    await page.goto("/");
    await expect(h1(page)).toBeVisible();
    await page.keyboard.press("Control+k");
    await page.keyboard.type("beallitas");
    await page.keyboard.press("Enter");
    await expect(page).toHaveURL("/settings");
  });
});

test("on a phone the settings are in the menu of the account", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto("/");
  const settings = page.getByRole("menuitem", { name: "Settings" });
  await expect(nav(page).getByRole("link", { name: "Settings" })).toBeHidden();
  await nav(page).getByRole("button", { name: "Your account" }).click();
  await settings.click();
  await expect(h1(page)).toHaveText("Settings");
  await expect(h1(page)).toBeFocused();
  await nav(page).getByRole("button", { name: "Your account" }).click();
  await settings.click();
  await expect(h1(page)).toBeFocused();
  // Beside the rail it would be there twice.
  await page.setViewportSize({ width: 1024, height: 800 });
  await nav(page).getByRole("button", { name: "Your account" }).click();
  await expect(page.getByRole("menuitem")).toHaveCount(1);
});

test("the main pages have shortcuts", async ({ page }) => {
  await page.goto("/");
  for (const [key, name] of [
    ["r", "Request access"],
    ["m", "My access"],
    ["a", "Approvals"],
    ["v", "Reviews"],
    ["t", "Tasks"],
    ["h", "Home"],
  ] as const) {
    await page.keyboard.press("g");
    await page.keyboard.press(key);
    await expect(h1(page)).toHaveText(name);
  }
});

test.describe("as an administrator on a phone", () => {
  test.use({ storageState: administratorSession });
  test("the menu of the account has the pages that the bar has no room for", async ({
    page,
  }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await page.goto("/");
    await expect(nav(page).locator("a:visible, button:visible")).toHaveCount(5);
    await nav(page).getByRole("button", { name: "Your account" }).click();
    await expect(page.getByRole("menuitem")).toHaveText([
      "Search and commands",
      "Reviews",
      "Tasks",
      "People",
      "Applications",
      "Audit log",
      "Access report",
      "Status",
      "Settings",
      "Sign out",
    ]);
    await page.getByRole("menuitem", { name: "Applications" }).click();
    await expect(h1(page)).toHaveText("Applications");
  });
});
