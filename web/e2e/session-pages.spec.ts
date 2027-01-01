// The pages around the session: before it, after it, and when something fails.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import { administer } from "./engine";
import { fillIn, person, signIn } from "./people";
import { expect, test } from "./test";

test.use({ storageState: { cookies: [], origins: [] } });

const h1 = (page: Page) => page.getByRole("heading", { level: 1 });
const account = (page: Page) =>
  page.getByRole("button", { name: "Your account" });
const comeBack = (page: Page) =>
  page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
const shots = process.env["SHOTS"];

/** Nothing on the page may name the engine. */
async function wantNoEngine(page: Page) {
  const text = await page.evaluate(
    () => `${document.title} ${document.body.innerText}`,
  );
  expect(text).not.toMatch(/keycloak/i);
}

test.beforeEach(({ problems }) => {
  problems.allow(/status of 401/);
});

test("nobody sees a page without signing in, and everybody returns to the page they wanted", async ({
  page,
}) => {
  const { username } = await person();
  await page.goto("/settings?from=mail#keyboard");
  await expect(page.locator("#username")).toBeVisible();
  await wantNoEngine(page);
  await fillIn(page, username);
  await expect(page).toHaveURL("/settings?from=mail#keyboard");
  await expect(h1(page)).toHaveText("Settings");
  // Only once: the home page stays reachable.
  await page.goto("/");
  await expect(h1(page)).toHaveText("Home");
});

test("the sign-in page has the language and the theme of the portal", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/signed-out");
  await page.evaluate(() => {
    localStorage.setItem("language", "hu");
    localStorage.setItem("theme", "dark");
  });
  await page.goto("/");
  await expect(page.locator("#username")).toBeVisible();
  await expect(page.locator("html")).toHaveAttribute("lang", "hu");
  await expect(page.locator("body")).toHaveCSS(
    "background-color",
    "rgb(10, 12, 15)",
  );
});

test("signing out with the keyboard leads to a page of its own", async ({
  page,
}) => {
  const { username } = await person();
  await signIn(page, username);
  await expect(h1(page)).toHaveText("Home");
  await account(page).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menu")).toContainText("Béla Kiss");
  await expect(page.getByRole("menuitem", { name: "Sign out" })).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL("/signed-out");
  await expect(page).toHaveTitle("You are signed out – Gopura");
  await expect(h1(page)).toHaveText("You are signed out");
  await expect(h1(page)).toBeFocused();
  await expect(page.getByText("You can close this page.")).toBeVisible();
  await wantNoEngine(page);
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.locator("#password")).toBeVisible();
});

test("the command palette signs out too", async ({ page }) => {
  await signIn(page, (await person()).username);
  await expect(h1(page)).toHaveText("Home");
  await page.keyboard.press("Control+k");
  await page.keyboard.type("sign out");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL("/signed-out");
});

test("a sign-out that the engine did not hear about says so", async ({
  page,
}) => {
  await signIn(page, (await person()).username);
  await page.route("**/api/v1/session", (route) =>
    route.request().method() === "DELETE"
      ? route.fulfill({ json: { everywhere: false } })
      : route.fallback(),
  );
  await account(page).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page.getByText("The sign-out is not complete.")).toBeVisible();
});

test("a sign-out that fails changes nothing", async ({ page, problems }) => {
  problems.allow(/status of 500|ERR_FAILED/);
  await signIn(page, (await person()).username);
  await page.route("**/api/v1/session", (route) =>
    route.request().method() === "DELETE"
      ? route.fulfill({ status: 500, body: "" })
      : route.fallback(),
  );
  await account(page).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(
    page.getByText("Something went wrong on our side."),
  ).toBeVisible();
  await expect(h1(page)).toHaveText("Home");
});

test("a session that ended elsewhere hides the page, and the sign-in returns to it", async ({
  page,
}) => {
  const { id, username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  await expect(h1(page)).toHaveText("Settings");
  await page.evaluate(() => fetch("/api/v1/session", { method: "DELETE" }));
  await comeBack(page);
  await expect(h1(page)).toHaveText("You are no longer signed in");
  await expect(h1(page)).toBeFocused();
  await expect(page).toHaveTitle("You are no longer signed in – Gopura");
  await expect(page.getByRole("navigation")).toHaveCount(0);
  await wantNoEngine(page);
  await page.getByRole("button", { name: "Sign in" }).click();
  await fillIn(page, username);
  await expect(page).toHaveURL("/settings");
  await expect(h1(page)).toHaveText("Settings");
  await administer("DELETE", `/users/${id}`);
});

test("signing out of a session that is over does not claim to be complete", async ({
  page,
}) => {
  await signIn(page, (await person()).username);
  await expect(h1(page)).toHaveText("Home");
  await page.context().clearCookies({ name: "__Host-gopura-session" });
  await account(page).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page).toHaveURL("/signed-out?everywhere=false");
  await expect(page.getByText("The sign-out is not complete.")).toBeVisible();
});

test("a tab shows nothing of the first person after somebody else signed in", async ({
  page,
  context,
}) => {
  // The same name, so that only the person differs.
  const [first, second] = [await person(), await person()];
  await signIn(page, first.username);
  await expect(h1(page)).toHaveText("Home");
  await page.evaluate(() => {
    document.body.dataset["of"] = "the first person";
  });
  const other = await context.newPage();
  await other.goto("/");
  await account(other).click();
  await other.getByRole("menuitem", { name: "Sign out" }).click();
  await other.getByRole("button", { name: "Sign in" }).click();
  await fillIn(other, second.username);
  await expect(h1(other)).toHaveText("Home");
  await comeBack(page);
  await expect(page.locator("body")).not.toHaveAttribute("data-of");
  await expect(h1(page)).toHaveText("Home");
});

test("two tabs wait for the sign-in, and it works in the older one", async ({
  page,
  context,
}) => {
  const { username } = await person();
  await page.goto("/settings");
  await expect(page.locator("#username")).toBeVisible();
  const newer = await context.newPage();
  await newer.goto("/");
  await expect(newer.locator("#username")).toBeVisible();
  await fillIn(page, username);
  await expect(page).toHaveURL("/settings");
  await expect(h1(page)).toHaveText("Settings");
});

test("a tab notices that the person signed in again", async ({
  page,
  context,
}) => {
  const { username } = await person();
  await signIn(page, username);
  await expect(h1(page)).toHaveText("Home");
  await page.context().clearCookies();
  await comeBack(page);
  await expect(h1(page)).toHaveText("You are no longer signed in");
  const other = await context.newPage();
  await signIn(other, username);
  await comeBack(page);
  await expect(h1(page)).toHaveText("Home");
});

test("nobody who is signed in reads that they are signed out", async ({
  page,
}) => {
  await signIn(page, (await person()).username);
  await page.goto("/signed-out");
  await expect(page).toHaveURL("/");
  await expect(h1(page)).toHaveText("Home");
});

test("a slow sign-out is shown and runs only once", async ({ page }) => {
  await signIn(page, (await person()).username);
  let calls = 0;
  let answer: () => void = () => undefined;
  const wait = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/api/v1/session", async (route) => {
    if (route.request().method() === "DELETE") {
      calls++;
      await wait;
    }
    await route.fallback();
  });
  for (let i = 0; i < 2; i++) {
    await account(page).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();
    await expect(page.getByText("Signing out…")).toBeVisible();
  }
  answer();
  await expect(page).toHaveURL("/signed-out");
  expect(calls).toBe(1);
});

test("an open tab does not keep the session alive", async ({ page }) => {
  await page.clock.install();
  await signIn(page, (await person()).username);
  await expect(h1(page)).toHaveText("Home");
  let calls = 0;
  page.on("request", (request) => {
    if (request.url().includes("/api/")) calls++;
  });
  await page.clock.runFor("02:00:00");
  expect(calls).toBe(0);
  // The count works.
  await comeBack(page);
  await expect.poll(() => calls).toBeGreaterThan(0);
});

test("a failed sign-in explains itself and can be repeated", async ({
  page,
}) => {
  for (const [reason, text] of [
    ["busy", "Too many people are signing in from your network"],
    ["expired", "It took too long"],
    ["unavailable", "Nobody can sign in at the moment."],
    ["failed", "Something went wrong on our side."],
    ["<b>else</b>", "Something went wrong on our side."],
  ] as const) {
    await page.goto(`/sign-in-failed?reason=${encodeURIComponent(reason)}`);
    await expect(h1(page)).toHaveText("The sign-in did not work");
    await expect(page.getByText(text)).toBeVisible();
    await wantNoEngine(page);
  }
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.locator("#username")).toBeVisible();
});

test("a portal that does not answer can be asked again", async ({
  page,
  problems,
}) => {
  problems.allow(/ERR_FAILED/);
  await page.route("**/api/v1/session", (route) => route.abort());
  await page.goto("/");
  await expect(h1(page)).toHaveText("The portal could not be opened");
  await expect(page).toHaveTitle("The portal could not be opened – Gopura");
  await page.getByRole("button", { name: "Try again" }).press("Enter");
  await expect(h1(page)).toBeFocused();
  await page.unroute("**/api/v1/session");
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.locator("#username")).toBeVisible();
});

for (const locale of ["en-US", "hu-HU"])
  for (const colorScheme of ["dark", "light"] as const)
    test.describe(`${locale}, ${colorScheme}`, () => {
      test.use({ locale, colorScheme });

      test("the pages are accessible and fit", async ({ page, problems }) => {
        problems.allow(/ERR_FAILED/);
        const look = async (name: string) => {
          for (const width of [1440, 1024, 390, 320]) {
            await page.setViewportSize({ width, height: 800 });
            expect(
              await page.evaluate(() => document.documentElement.scrollWidth),
            ).toBeLessThanOrEqual(width);
            if (shots)
              await page.screenshot({
                path: `${shots}/${name}-${locale}-${colorScheme}-${String(width)}.png`,
              });
          }
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations.map(({ id }) => id)).toEqual([]);
        };
        for (const [name, path] of [
          ["signed-out", "/signed-out"],
          ["still-open", "/signed-out?everywhere=false"],
          ["failed", "/sign-in-failed?reason=expired"],
        ] as const) {
          await page.goto(path);
          await expect(h1(page)).toBeVisible();
          await look(name);
        }
        await page.route("**/api/v1/session", (route) => route.abort());
        await page.goto("/");
        await expect(page.getByRole("alert")).toBeVisible();
        await look("start-failed");
        await page.unroute("**/api/v1/session");
        await signIn(page, (await person()).username);
        await expect(h1(page)).toBeVisible();
        await page.locator("nav button[aria-haspopup=menu]").click();
        // On a phone it has the search, the reviews, the tasks and the settings too.
        await expect(page.getByRole("menuitem")).toHaveCount(5);
        await look("menu");
        await page.keyboard.press("Escape");
        // On a phone it must not cover the bar.
        await page.setViewportSize({ width: 390, height: 800 });
        await page.locator("nav button[aria-haspopup=menu]").click();
        const menu = await page.getByRole("menu").boundingBox();
        const bar = await page.getByRole("navigation").boundingBox();
        expect((menu?.y ?? 0) + (menu?.height ?? 800)).toBeLessThanOrEqual(
          bar?.y ?? 0,
        );
        if (shots)
          await page.screenshot({
            path: `${shots}/phone-menu-${locale}-${colorScheme}.png`,
          });
        await page.keyboard.press("Escape");
        await expect(page.getByRole("menuitem")).toHaveCount(0);
        await page.context().clearCookies();
        await comeBack(page);
        await expect(page.getByRole("navigation")).toHaveCount(0);
        await look("ended");
      });
    });
