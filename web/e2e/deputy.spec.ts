// Whoever is away chooses a deputy in the settings.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import { person, signIn } from "./people";
import { expect, settled, test } from "./test";

test.use({ storageState: { cookies: [], origins: [] } });

const section = (page: Page) => page.locator("#deputy");
const colleague = (page: Page) =>
  section(page).getByRole("button", { name: /^Who decides for you/ });
const inDays = (days: number) =>
  new Date(Date.now() + days * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

test("somebody chooses a deputy, and ends it", async ({
  page,
  browser,
  problems,
}) => {
  const [away, here] = [await person(), await person()];
  const other = await browser.newPage();
  problems.watch(other);
  await signIn(other, here.username);
  await other.close();
  await signIn(page, away.username);
  await page.goto("/settings#deputy");

  // Without a person and a last day nothing is sent, and the first mistake gets the focus.
  const choose = section(page).getByRole("button", { name: "Choose deputy" });
  await choose.click();
  await expect(
    section(page).getByText("Choose somebody who works here."),
  ).toBeVisible();
  await expect(colleague(page)).toBeFocused();

  await page.keyboard.press("Enter");
  const search = page.getByPlaceholder("Type at least two letters");
  await expect(page.getByRole("option")).toHaveCount(0);
  await search.fill(here.username);
  await expect(page.getByRole("option")).toHaveCount(1);
  await page.getByRole("option", { name: here.username }).click();
  await expect(colleague(page)).toContainText("Béla Kiss");

  await section(page).getByLabel("Last day").fill(inDays(-3));
  await choose.click();
  await expect(
    section(page).getByText("Choose a day from this period"),
  ).toBeVisible();
  await expect(section(page).getByLabel("Last day")).toBeFocused();
  await settled(page);
  expect(
    (await new AxeBuilder({ page }).include("#deputy").analyze()).violations,
  ).toEqual([]);

  await section(page).getByLabel("Last day").fill(inDays(10));
  await choose.click();
  const chosen = section(page).getByText("Béla Kiss can decide for you from");
  await expect(chosen).toBeVisible();
  await expect(
    section(page).getByRole("heading", { name: "Deputy" }),
  ).toBeFocused();
  await settled(page);
  expect(
    (await new AxeBuilder({ page }).include("#deputy").analyze()).violations,
  ).toEqual([]);

  await page.reload();
  await expect(chosen).toBeVisible();
  await section(page).getByRole("button", { name: "End deputy" }).click();
  await expect(choose).toBeVisible();
  await expect(
    section(page).getByRole("heading", { name: "Deputy" }),
  ).toBeFocused();
  await page.reload();
  await expect(choose).toBeVisible();
});

test("a deputy is chosen only after a fresh sign-in", async ({ page }) => {
  const { username } = await person();
  await signIn(page, username);
  const asked: string[] = [];
  await page.route("**/api/v1/sign-in?*", (route) => {
    asked.push(new URL(route.request().url()).searchParams.get("again") ?? "");
    return route.fulfill({ status: 303, headers: { Location: "/" } });
  });
  await page.route("**/api/v1/session/deputy", (route) =>
    route.fulfill({
      json: {
        today: "2027-03-10",
        latestDay: "2028-03-10",
        signInAgain: asked.length === 0,
      },
    }),
  );
  await page.goto("/settings");
  await expect(
    section(page).getByRole("button", { name: "Choose deputy" }),
  ).toHaveCount(0);
  await section(page).getByRole("button", { name: "Sign in again" }).click();
  await expect(page).toHaveURL("/settings#deputy");
  await expect(
    section(page).getByRole("button", { name: "Choose deputy" }),
  ).toBeVisible();
  expect(asked).toEqual(["true"]);
});

test("nobody finds themselves, and nobody's address is shown", async ({
  page,
}) => {
  const { username } = await person();
  await signIn(page, username);
  await page.goto("/settings#deputy");
  await colleague(page).click();
  const answer = page.waitForResponse("**/api/v1/colleagues?*");
  await page.getByPlaceholder("Type at least two letters").fill(username);
  expect(await (await answer).json()).toEqual({ people: [] });
  await expect(
    page.getByText("Nobody matches", { exact: false }),
  ).toBeVisible();
});

test("a deputy who has left decides nothing, and the page says so", async ({
  page,
}) => {
  const { username } = await person();
  await page.route("**/api/v1/session/deputy", (route) =>
    route.fulfill({
      json: {
        today: "2027-03-10",
        latestDay: "2028-03-10",
        signInAgain: true,
        deputy: {
          id: "00000000-0000-4000-8000-000000000001",
          username: "jane",
          displayName: "Jane Doe",
          firstDay: "2027-03-01",
          lastDay: "2027-03-20",
          active: false,
        },
      },
    }),
  );
  await signIn(page, username);
  await page.goto("/settings#deputy");
  await expect(
    section(page).getByText("Jane Doe no longer works here"),
  ).toBeVisible();
});
