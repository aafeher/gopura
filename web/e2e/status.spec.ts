// The page for administrators that says whether the installation has a problem.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Report = components["schemas"]["StatusReport"];

test.use({ storageState: administratorSession });

const shot = async (page: Page, name: string) => {
  if (process.env["SHOTS"])
    await page.screenshot({
      path: `${process.env["SHOTS"]}/${name}.png`,
      fullPage: true,
    });
};
const answerWith = (page: Page, checks: Report["checks"]) =>
  page.route("**/api/v1/status", (route) =>
    route.fulfill({ json: { checkedAt: "2027-03-10T09:00:00Z", checks } }),
  );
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
