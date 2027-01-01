// The page for administrators that says whether the installation has a problem.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Report = components["schemas"]["StatusReport"];
type Difference = components["schemas"]["Difference"];

test.use({ storageState: administratorSession });

const shot = async (page: Page, name: string) => {
  if (process.env["SHOTS"])
    await page.screenshot({
      path: `${process.env["SHOTS"]}/${name}.png`,
      fullPage: true,
    });
};
const answerWith = async (
  page: Page,
  checks: Report["checks"],
  differences: Difference[] = [],
) => {
  await page.route("**/api/v1/status", (route) =>
    route.fulfill({ json: { checkedAt: "2027-03-10T09:00:00Z", checks } }),
  );
  await page.route("**/api/v1/differences", (route) =>
    route.fulfill({ json: { differences } }),
  );
};
const well: Report["checks"] = [
  { check: "database", code: "database.ok", state: "ok" },
  { check: "jobs", code: "jobs.ok", state: "ok", count: 1234 },
  { check: "sign_in", code: "sign_in.ok", state: "ok" },
];
const badly: Report["checks"] = [
  ...well,
  { check: "mail", code: "mail.failed", state: "problem" },
  {
    check: "certificate",
    code: "certificate.ends_soon",
    state: "warning",
    at: "2027-03-20T09:00:00Z",
  },
  { check: "backup", code: "backup.never", state: "problem" },
];

test("the status of this installation", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("link", { name: "Status", exact: true }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("Status");
  // The database, the engine and the mail server of the tests are real.
  for (const name of ["Database", "Sign-in", "E-mail"])
    await expect(
      page.getByRole("listitem").filter({
        has: page.getByRole("heading", { name, exact: true }),
      }),
    ).toContainText("In order");
});

test("problems come first, with what helps", async ({ page }) => {
  await answerWith(page, badly);
  await page.goto("/status");
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(
    "2 problems",
  );
  await expect(page.locator("main li h3")).toHaveText([
    "E-mail",
    "Backup",
    "Certificate",
    "Database",
    "Background work",
    "Sign-in",
  ]);
  const backup = page.locator("main li").nth(1);
  await expect(backup).toContainText("sudo ./backup.sh --schedule");
  await expect(page.locator("main li").nth(2)).toContainText("Mar 20, 2027");
  await expect(page.locator("main li").nth(4)).toContainText("1,234");
  await expect(page.locator("main")).toContainText("gopura doctor");

  // After the repair.
  await answerWith(page, well);
  const again = page.getByRole("button", { name: "Check again" });
  await again.focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(
    "The checks found no problem",
  );
  await expect(page.locator("main")).not.toContainText("gopura doctor");
  await expect(again).toBeFocused();
});

test("only a warning", async ({ page }) => {
  await answerWith(
    page,
    badly.filter(({ state }) => state !== "problem"),
  );
  await page.goto("/status");
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(
    "Nothing is broken, but something needs attention",
  );
});

test("a failure can be repeated", async ({ page, problems }) => {
  problems.allow(/ERR_FAILED/);
  await page.route("**/api/v1/status", (route) => route.abort());
  await page.goto("/status");
  await expect(page.getByRole("alert").getByRole("button")).toBeVisible();
  await answerWith(page, well);
  await page.getByRole("alert").getByRole("button").click();
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(
    "The checks found no problem",
  );
});

for (const language of ["en", "hu"])
  for (const colorScheme of ["dark", "light"] as const)
    test(`looks right: ${language}, ${colorScheme}`, async ({ page }) => {
      await page.addInitScript((language) => {
        localStorage.setItem("language", language);
      }, language);
      await page.emulateMedia({ colorScheme });
      await answerWith(page, badly);
      await page.goto("/status");
      await expect(page.locator("main li")).toHaveCount(6);
      for (const width of [1440, 1024, 390, 320]) {
        await page.setViewportSize({ width, height: 800 });
        await settled(page);
        expect(
          await page.evaluate(
            () =>
              document.documentElement.scrollWidth -
              document.documentElement.clientWidth,
          ),
        ).toBe(0);
        await shot(page, `status-${language}-${colorScheme}-${String(width)}`);
      }
      const { violations } = await new AxeBuilder({ page }).analyze();
      expect(violations).toEqual([]);
    });

test.describe("somebody who is no administrator", () => {
  test.use({ storageState: signedIn });
  test("does not get the page", async ({ page }) => {
    await page.goto("/status");
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "This page is not for you",
    );
    await expect(
      page.getByRole("link", { name: "Status", exact: true }),
    ).toHaveCount(0);
  });
});

const differing = (): Difference[] => [
  {
    id: "0194d3a0-0000-7000-8000-000000000001",
    kind: "extra",
    since: "2027-03-09T03:00:00Z",
    person: {
      id: "0194d3a0-0000-7000-8000-000000000011",
      displayName: "Anna Kovács",
      username: "anna",
    },
    account: "anna",
    application: {
      id: "0194d3a0-0000-7000-8000-000000000021",
      name: { en: "Wiki", hu: "Tudástár" },
    },
    role: {
      id: "0194d3a0-0000-7000-8000-000000000031",
      name: { en: "Editor", hu: "Szerkesztő" },
    },
    roleKey: "editor",
  },
  {
    id: "0194d3a0-0000-7000-8000-000000000002",
    kind: "extra",
    since: "2027-03-10T03:00:00Z",
    account: "service-by-hand",
    application: {
      id: "0194d3a0-0000-7000-8000-000000000021",
      name: { en: "Wiki", hu: "Tudástár" },
    },
    roleKey: "made-by-hand",
  },
  {
    id: "0194d3a0-0000-7000-8000-000000000003",
    kind: "missing",
    since: "2027-03-10T03:00:00Z",
    person: {
      id: "0194d3a0-0000-7000-8000-000000000012",
      displayName: "John Roe",
      username: "john",
    },
    account: "john",
    application: {
      id: "0194d3a0-0000-7000-8000-000000000021",
      name: { en: "Wiki", hu: "Tudástár" },
    },
    role: {
      id: "0194d3a0-0000-7000-8000-000000000032",
      name: { en: "Reader", hu: "Olvasó" },
    },
    roleKey: "reader",
  },
];
const found: Report["checks"] = [
  ...well,
  { check: "drift", code: "drift.found", state: "warning", count: 3 },
];

test("access that differs is corrected one by one", async ({
  page,
  problems,
}) => {
  problems.allow(/status of (500|404)/);
  const differences = differing();
  await answerWith(page, found, differences);
  let fails = true;
  const corrected: string[] = [];
  await page.route("**/api/v1/differences/*/correction", (route) => {
    if (fails) return route.fulfill({ status: 500, body: "" });
    const at = differences.findIndex(({ id }) =>
      route.request().url().includes(id),
    );
    corrected.push(...differences.splice(at, 1).map(({ account }) => account));
    return route.fulfill({ status: 204 });
  });
  await page.goto("/status");
  const list = page.getByRole("region", { name: "Access that differs" });
  await expect(list.getByRole("listitem")).toHaveCount(3);
  await expect(list.getByRole("listitem").nth(0)).toContainText(
    "nobody has approved it",
  );
  await expect(list.getByRole("listitem").nth(1)).toContainText(
    "Unknown account",
  );
  await expect(list.getByRole("listitem").nth(1)).toContainText(
    "service-by-hand",
  );
  await expect(list.getByRole("listitem").nth(2)).toContainText(
    "although it is approved",
  );
  await shot(page, "drift");

  await list
    .getByRole("button", { name: "Take away: Editor (Wiki), Anna Kovács" })
    .click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toContainText("Take the role Editor away");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  expect(corrected).toEqual([]);

  const give = list.getByRole("button", {
    name: "Give again: Reader (Wiki), John Roe",
  });
  await give.click();
  const confirm = dialog.getByRole("button", { name: "Give again" });
  await confirm.click();
  await expect(dialog.getByRole("alert")).toBeVisible();
  fails = false;
  await confirm.click();
  await expect(give).toHaveCount(0);
  expect(corrected).toEqual(["john"]);
  await expect(list.getByRole("status")).toContainText("The next check");
  await expect(list.getByRole("heading")).toBeFocused();

  // Somebody else is faster, and the portal needs a moment to say what is left.
  await page.route("**/api/v1/differences/*/correction", (route) =>
    route.fulfill({
      status: 404,
      contentType: "application/problem+json",
      body: JSON.stringify({ code: "request.not_found", status: 404 }),
    }),
  );
  let answer = (): void => undefined;
  const waits = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/api/v1/differences", async (route) => {
    await waits;
    await route.fulfill({ json: { differences: differences.slice(1) } });
  });
  const take = list.getByRole("button", { name: /^Take away: .*Anna Kovács/ });
  await take.click();
  await dialog.getByRole("button", { name: "Take away" }).click();
  await expect(take).toHaveCount(0);
  await expect(list.getByRole("status")).toContainText("settled already");
  await expect(list.getByRole("heading")).toBeFocused();
  answer();
  await expect(list.getByRole("listitem")).toHaveCount(1);
  await expect(list.getByRole("heading")).toBeFocused();
});

for (const language of ["en", "hu"])
  for (const scheme of ["light", "dark"] as const)
    test(`access that differs on a phone, ${language}, ${scheme}`, async ({
      page,
    }) => {
      await page.addInitScript((tag) => {
        localStorage.setItem("language", tag);
      }, language);
      await page.emulateMedia({ colorScheme: scheme });
      await page.setViewportSize({ width: 360, height: 800 });
      await answerWith(page, found, differing());
      await page.goto("/status");
      await expect(page.getByText("service-by-hand")).toBeVisible();
      await settled(page);
      expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);
      const wide = await page.evaluate(
        () =>
          document.documentElement.scrollWidth -
          document.documentElement.clientWidth,
      );
      expect(wide).toBe(0);
      await shot(page, `drift-${language}-${scheme}`);
    });
