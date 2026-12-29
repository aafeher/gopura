// The language and the theme belong to the person, and not to the browser.
import type { Browser, Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { person, signIn } from "./people";
import { expect, test } from "./test";

test.use({ storesSettings: true, storageState: { cookies: [], origins: [] } });

type Settings = components["schemas"]["SettingsChange"];

const saved = "**/api/v1/session/settings";

const languageStored = (page: Page, language: string) =>
  page.waitForResponse(
    (answer) =>
      answer.request().method() === "PATCH" &&
      (answer.request().postDataJSON() as Settings).language === language,
  );

const settingsOf = async (page: Page) =>
  (await (await page.request.get("/api/v1/session")).json()) as Settings;

async function device(
  browser: Browser,
  username: string,
  watch: (page: Page) => void,
) {
  const page = await (
    await browser.newContext({
      storageState: { cookies: [], origins: [] },
      locale: "en",
      colorScheme: "light",
    })
  ).newPage();
  watch(page);
  await signIn(page, username);
  return page;
}

test("another device follows, also back to the browser and the system", async ({
  browser,
  problems,
}) => {
  const { username } = await person();
  const one = await device(browser, username, problems.watch);
  await one.goto("/settings");
  await one.getByRole("radio", { name: "Dark" }).click();
  const stored = languageStored(one, "hu");
  await one.getByRole("radio", { name: "Magyar" }).click();
  expect((await stored).status()).toBe(204);

  const other = await device(browser, username, problems.watch);
  await expect(other.getByRole("heading", { level: 1 })).toHaveText("Kezdőlap");
  await expect(other.locator("html")).toHaveClass(/dark/);
  // From here on the pages of the sign-in know it too.
  expect(
    await other.evaluate(() => [
      localStorage.getItem("theme"),
      localStorage.getItem("language"),
    ]),
  ).toEqual(["dark", "hu"]);

  await other.goto("/settings");
  await other.getByRole("radio", { name: "A rendszer témája" }).click();
  const back = languageStored(other, "browser");
  await other.getByRole("radio", { name: "A böngésző nyelve" }).click();
  await back;
  await one.reload();
  await expect(one.getByRole("heading", { level: 1 })).toHaveText("Settings");
  await expect(one.locator("html")).not.toHaveClass(/dark/);
  await expect(
    one.getByRole("radio", { name: "Same as the browser" }),
  ).toBeChecked();
});

test("whoever has not chosen keeps what the browser remembers", async ({
  browser,
  problems,
}) => {
  const { username } = await person();
  const page = await device(browser, username, problems.watch);
  const asked: string[] = [];
  page.on("request", (request) => asked.push(request.method()));
  await page.evaluate(() => {
    localStorage.setItem("theme", "dark");
  });
  await page.reload();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Home");
  await expect(page.locator("html")).toHaveClass(/dark/);
  expect(asked).not.toContain("PATCH");
});

test("a choice that could not be stored says so, and goes along with the next one", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 500/);
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  await page.route(saved, (route) => route.fulfill({ status: 500, body: "" }));
  await page.getByRole("radio", { name: "Dark" }).click();
  const notice = page.getByRole("status").getByText(/could not be saved/);
  await expect(notice).toBeVisible();
  await expect(page.locator("html")).toHaveClass(/dark/);
  await page.unroute(saved);
  const next = page.waitForRequest(saved);
  await page.getByRole("radio", { name: "Magyar" }).click();
  expect((await next).postDataJSON()).toMatchObject({
    theme: "dark",
    language: "hu",
  });
  await expect(
    page.getByRole("status").getByText(/nem sikerült elmenteni/),
  ).toHaveCount(0);
  await expect
    .poll(() => settingsOf(page))
    .toMatchObject({ theme: "dark", language: "hu" });
});

/** Holds the first request back until the returned function is called. */
async function hold(page: Page, address: string, answerFirst = false) {
  let release: () => void = () => undefined;
  const released = new Promise<void>((resolve) => (release = resolve));
  await page.route(
    address,
    async (route) => {
      if (answerFirst) {
        const response = await route.fetch();
        await released;
        await route.fulfill({ response });
      } else {
        await released;
        await route.continue();
      }
    },
    { times: 1 },
  );
  return release;
}

/** What the page does when the person comes back to the tab. */
const comeBack = (page: Page) =>
  page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));

const isDark = /dark/;

test("of two quick choices the last one is stored", async ({ page }) => {
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  const sent: unknown[] = [];
  page.on("request", (request) => {
    if (request.method() === "PATCH")
      sent.push((request.postDataJSON() as Settings).theme);
  });
  const release = await hold(page, saved);
  await page.getByRole("radio", { name: "Dark" }).click();
  await page.getByRole("radio", { name: "Light" }).click();
  await expect(page.locator("html")).not.toHaveClass(isDark);
  expect(sent).toEqual(["dark"]);
  const second = page.waitForResponse(
    (answer) =>
      answer.request().method() === "PATCH" &&
      (answer.request().postDataJSON() as Settings).theme === "light",
  );
  release();
  await second;
  expect(await settingsOf(page)).toMatchObject({ theme: "light" });
});

test("a choice that could not be stored does not replace a newer one of another tab", async ({
  page,
  context,
  problems,
}) => {
  problems.allow(/status of 500/);
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  await page.route(saved, (route) => route.fulfill({ status: 500, body: "" }));
  await page.getByRole("radio", { name: "Dark" }).click();
  const notice = page.getByRole("status").getByText(/could not be saved/);
  await expect(notice).toBeVisible();
  await page.unroute(saved);

  const other = await context.newPage();
  problems.watch(other);
  await other.goto("/settings");
  const stored = other.waitForResponse(saved);
  await other.getByRole("radio", { name: "Light" }).click();
  await stored;
  await expect(notice).toBeHidden();
  const sent: unknown[] = [];
  page.on("request", (request) => {
    if (request.method() === "PATCH") sent.push(request.postDataJSON());
  });
  const looked = page.waitForResponse("**/api/v1/session");
  await comeBack(page);
  await looked;
  const next = page.waitForResponse(saved);
  await page.getByRole("radio", { name: "Magyar" }).click();
  await next;
  expect(sent).toHaveLength(1);
  expect(sent[0]).not.toHaveProperty("theme");
  await expect(page.locator("html")).not.toHaveClass(isDark);
  expect(await settingsOf(page)).toMatchObject({
    theme: "light",
    language: "hu",
  });
});

test("an answer from before the choice does not undo it", async ({ page }) => {
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  const first = page.waitForResponse(saved);
  await page.getByRole("radio", { name: "Light" }).click();
  await first;
  const release = await hold(page, "**/api/v1/session", true);
  const asked = page.waitForRequest("**/api/v1/session");
  await comeBack(page);
  await asked;
  const second = page.waitForResponse(saved);
  await page.getByRole("radio", { name: "Dark" }).click();
  await second;
  const looked = page.waitForResponse("**/api/v1/session");
  release();
  await (await looked).finished();
  // Two frames later the interface has worked with the answer.
  await page.evaluate(
    () =>
      new Promise((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(resolve)),
      ),
  );
  await expect(page.locator("html")).toHaveClass(isDark);
});

test("nothing is stored with somebody who signed in with the same browser", async ({
  page,
  context,
  problems,
}) => {
  problems.allow(/status of 409/);
  const [one, two] = [await person(), await person()];
  await signIn(page, one.username);
  await page.goto("/settings");
  await expect(page.getByRole("radio", { name: "Dark" })).toBeVisible();
  await context.clearCookies();
  const other = await context.newPage();
  problems.watch(other);
  await signIn(other, two.username);
  const reloaded = page.waitForEvent("load");
  await page.getByRole("radio", { name: "Dark" }).click();
  await reloaded;
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Settings");
  const now = await settingsOf(page);
  expect(now).not.toHaveProperty("theme");
});

test("a choice at the end of the session says that it is not stored", async ({
  page,
  context,
  problems,
}) => {
  problems.allow(/status of 401/);
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  await expect(page.getByRole("radio", { name: "Dark" })).toBeVisible();
  await context.clearCookies();
  await page.getByRole("radio", { name: "Dark" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText(
    "You are no longer signed in",
  );
  await expect(page.getByText(/could not be saved/)).toBeVisible();
});

test("a stored language that does not load is reported", async ({
  page,
  problems,
}) => {
  problems.allow(/ERR_FAILED/);
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings");
  const stored = page.waitForResponse(saved);
  await page.getByRole("radio", { name: "Magyar" }).click();
  await stored;
  await page.evaluate(() => {
    localStorage.removeItem("language");
  });
  await page.route("**/assets/hu-*.js", (route) => route.abort());
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Home");
  await expect(
    page.getByRole("status").getByText(/could not be loaded/),
  ).toBeVisible();
});
