// The access report: who had access on a day, as a page, as a table and on paper.
import { readFile } from "node:fs/promises";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Report = components["schemas"]["Report"];

test.use({ storageState: administratorSession });

const title = (page: Page) => page.getByRole("heading", { level: 1 });
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
const person = (number: number, username: string, displayName: string) => ({
  id: id(number),
  username,
  displayName,
});
const anna = person(1, "anna", "Anna Kovács-Szentgyörgyi");
const bela = person(2, "bela", "=Béla Kiss");
const max = person(3, "max", "Max Boss");
const reader = { id: id(21), name: { en: "Reader", hu: "Olvasó" } };
const report: Report = {
  day: "2027-03-10",
  today: "2027-06-01",
  applications: [
    {
      id: id(11),
      name: { en: "Wiki", hu: "Tudástár" },
      connection: "oidc",
      retired: false,
    },
    {
      id: id(12),
      name: { en: "Archive", hu: "Irattár" },
      connection: "manual",
      retired: true,
    },
    {
      id: id(13),
      name: { en: "Payroll", hu: "Bérszámfejtés" },
      connection: "oidc",
      retired: false,
    },
  ],
  access: [
    {
      id: id(31),
      applicationId: id(11),
      state: "active",
      person: anna,
      role: reader,
      since: "2027-01-10",
      lastDay: "2027-06-08",
      approvals: [
        { by: max, on: "2027-01-09" },
        { by: bela, on: "2027-01-10" },
      ],
      confirmed: { by: max, on: "2027-02-20" },
    },
    {
      id: id(32),
      applicationId: id(11),
      state: "active",
      person: bela,
      role: reader,
      since: "2027-01-10",
      lastDay: "2027-06-08",
      endedOn: "2027-03-10",
      endReason: "review",
      approvals: [{ by: max, on: "2027-01-10" }],
    },
    {
      id: id(33),
      applicationId: id(12),
      state: "waits",
      person: anna,
      role: reader,
      since: "2027-03-09",
      lastDay: "2027-03-20",
      approvals: [{ by: max, on: "2027-03-09" }],
    },
    {
      id: id(34),
      applicationId: id(12),
      state: "left",
      person: max,
      role: reader,
      since: "2027-01-10",
      lastDay: "2027-03-07",
      endedOn: "2027-03-08",
      endReason: "expired",
      approvals: [{ by: bela, on: "2027-01-10" }],
    },
  ],
  portalRoles: [
    { role: "administrator", person: max, since: "2027-01-01" },
    {
      role: "administrator",
      person: anna,
      since: "2027-01-01",
      endedOn: "2027-03-10",
    },
  ],
  differences: 1,
  checkedOn: "2027-03-10",
};
/** Answers in the place of the portal, and keeps which days were asked for. */
async function pretend(page: Page) {
  const asked: (string | null)[] = [];
  await page.route("**/api/v1/report*", (route) => {
    const day = new URL(route.request().url()).searchParams.get("day");
    asked.push(day);
    return route.fulfill({ json: { ...report, day: day ?? report.day } });
  });
  return asked;
}

test("who had access on a day", async ({ page }) => {
  const asked = await pretend(page);
  await page.goto("/report");
  await expect(title(page)).toHaveText("Access report");
  await page.getByLabel("Day", { exact: true }).fill("2027-03-10");
  await page.getByLabel("Day", { exact: true }).blur();
  await expect(page).toHaveURL(/day=2027-03-10/);
  expect(asked).toEqual([null, "2027-03-10"]);
  await expect(
    page.getByRole("heading", { name: "Access on Mar 10, 2027" }),
  ).toBeVisible();

  const wiki = page.getByRole("heading", { name: "Wiki" }).locator("../..");
  const row = wiki.getByRole("listitem").first();
  await expect(row).toContainText("Anna Kovács-Szentgyörgyi");
  await expect(row).toContainText("Max Boss, Jan 9, 2027");
  await expect(row).toContainText("=Béla Kiss, Jan 10, 2027");
  await expect(row).toContainText("Max Boss, Feb 20, 2027");
  // As it was on that day, and not as it is now.
  await expect(row).toContainText("90 days left");
  await expect(wiki.getByRole("listitem").nth(1)).toContainText(
    "Ended on Mar 10, 2027",
  );
  const archive = page
    .getByRole("heading", { name: "Archive" })
    .locator("../..");
  await expect(archive).toContainText("Being set up");
  await expect(archive).toContainText("Ended, but not taken away yet");
  await expect(
    page.getByRole("heading", { name: "Payroll" }).locator("../.."),
  ).toContainText("Nobody had access.");

  // One application, in the address.
  await page.getByRole("combobox", { name: "Application" }).click();
  await page.getByRole("option", { name: "Wiki" }).click();
  await expect(page).toHaveURL(/application=/);
  await expect(page.getByRole("heading", { name: "Archive" })).toBeHidden();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Wiki" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Archive" })).toBeHidden();
});

test("the table holds what the page shows", async ({ page }) => {
  await pretend(page);
  const table = async () => {
    const [file] = await Promise.all([
      page.waitForEvent("download"),
      page.getByRole("button", { name: "Save as CSV" }).click(),
    ]);
    expect(file.suggestedFilename()).toBe("access-2027-03-10.csv");
    return (await readFile(await file.path(), "utf8")).trimEnd().split("\r\n");
  };
  await page.goto("/report?day=2027-03-10");
  const all = await table();
  expect(all).toHaveLength(7);
  expect(all[1]).toBe(
    'Wiki,Reader,Anna Kovács-Szentgyörgyi,anna,Active,2027-01-10,2027-06-08,,,"Max Boss (max) 2027-01-09; =Béla Kiss (bela) 2027-01-10",Max Boss (max),2027-02-20',
  );
  // A spreadsheet must not run the name of a person.
  expect(all[2]).toContain("Wiki,Reader,'=Béla Kiss,bela");
  expect(all[5]).toBe(
    "Gopura,Administrator,Max Boss,max,Active,2027-01-01,,,,,,",
  );
  expect(all[6]).toBe(
    "Gopura,Administrator,Anna Kovács-Szentgyörgyi,anna,Ended on this day,2027-01-01,,2027-03-10,,,,",
  );
  await page.goto(`/report?day=2027-03-10&application=${id(12)}`);
  expect(await table()).toHaveLength(3);
});

test("on paper there is only the report, in light colors", async ({ page }) => {
  await pretend(page);
  await page.addInitScript(() => {
    window.print = () => {
      document.documentElement.dataset["printed"] = "yes";
    };
  });
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto("/report?day=2027-03-10");
  await page.getByRole("button", { name: "Print or save as PDF" }).click();
  await expect(page.locator("html[data-printed]")).toBeAttached();
  await page.emulateMedia({ media: "print", colorScheme: "dark" });
  await expect(page.getByRole("navigation")).toBeHidden();
  await expect(page.getByRole("button")).toHaveCount(0);
  await expect(page.getByText("Mar 10, 2027").first()).toBeVisible();
  const only = page.getByText("Only one application was chosen");
  await expect(only).toHaveCount(0);
  expect(
    await page.evaluate(() => getComputedStyle(document.body).backgroundColor),
  ).toBe("rgb(244, 246, 248)");
  if (process.env["SHOTS"])
    await page.pdf({
      path: `${process.env["SHOTS"]}/report.pdf`,
      format: "A4",
    });
  // Whoever reads the paper has to know that something is missing.
  await page.goto(`/report?day=2027-03-10&application=${id(12)}`);
  await expect(only).toBeVisible();
});

test("the real portal answers, but only an administrator", async ({
  page,
  browser,
  problems,
}) => {
  await page.goto("/report");
  await expect(page.getByText(/, until now$/)).toBeVisible();
  await expect(
    page.getByRole("heading", { name: "Roles in the portal itself" }),
  ).toBeVisible();
  const day = new Date(Date.now() + 3 * 24 * 60 * 60 * 1000);
  problems.allow(/status of 422/);
  await page.goto(`/report?day=${day.toISOString().slice(0, 10)}`);
  await expect(page.getByRole("alert")).toBeVisible();

  const ordinary = await browser.newContext({ storageState: signedIn });
  expect((await ordinary.request.get("/api/v1/report")).status()).toBe(403);
  await ordinary.close();
});

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`everything fits and is accessible: ${language}, ${colorScheme}`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme });
      await page.addInitScript((tag) => {
        localStorage.setItem("language", tag);
      }, language);
      await pretend(page);
      await page.goto("/report?day=2027-03-10");
      await expect(page.locator("main section").first()).toBeVisible();
      for (const width of [1440, 1024, 390, 320]) {
        await page.setViewportSize({ width, height: 800 });
        await settled(page);
        expect(
          await page.evaluate(
            () => document.documentElement.scrollWidth - innerWidth,
          ),
          `${String(width)} px`,
        ).toBeLessThanOrEqual(0);
        if (process.env["SHOTS"])
          await page.screenshot({
            path: `${process.env["SHOTS"]}/report-${language}-${colorScheme}-${String(width)}.png`,
            fullPage: true,
          });
        if (width === 1024 || width === 320) continue;
        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations).toEqual([]);
      }
    });
  }
}
