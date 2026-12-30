// The audit log: the list with its filters, and the details of an entry.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Schemas = components["schemas"];

test.use({ storageState: administratorSession });

const rows = (page: Page) => page.locator("main li a[data-entry]");
const title = (page: Page) => page.locator("[data-title]").last();
const shot = async (page: Page, name: string) => {
  if (process.env["SHOTS"])
    await page.screenshot({ path: `${process.env["SHOTS"]}/${name}.png` });
};
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;

const anna = {
  id: id(1),
  username: "anna",
  displayName: "Anna Kovács-Szentgyörgyi",
};
const max = { id: id(2), username: "max", displayName: "Max Boss" };
const application = { id: id(3), name: { en: "Wiki", hu: "Tudástár" } };
const role = { id: id(4), name: { en: "Reader", hu: "Olvasó" } };
const hash = "5f0c".repeat(16);
const entries: Schemas["LogEntryDetails"][] = [
  {
    id: "105",
    at: "2027-03-10T09:00:00Z",
    action: "access.ended",
    person: anna,
    application,
    role,
    changes: [{ field: "reason", after: ["expired"] }],
    position: 104,
    hash,
  },
  {
    id: "104",
    at: "2027-03-08T10:00:00Z",
    action: "request.approved",
    actor: max,
    person: anna,
    application,
    role,
    inPlaceOf: { id: id(5), username: "jane", displayName: "Jane Doe" },
    changes: [],
    position: 103,
    hash,
  },
  {
    id: "103",
    at: "2027-03-07T10:00:00Z",
    action: "application.changed",
    actor: max,
    application,
    changes: [
      { field: "fields", after: ["name", "description"] },
      { field: "owner", after: ["Max Boss"], before: ["Jane Doe"] },
      { field: "pkce", after: ["true"], before: ["false"] },
      {
        field: "redirectUris",
        after: ["https://wiki.example.org/callback", "https://wiki.test/in"],
        before: ["https://wiki.example.org/a/much/longer/address/callback"],
      },
      { field: "status", after: [], before: ["active"] },
      { field: "maxDays", after: ["90"], before: [] },
      { field: "manager", after: [], before: [] },
    ],
    hash: "",
  },
];

/** Answers in the place of the portal, and returns what was asked for. */
async function pretend(page: Page): Promise<string[]> {
  const asked: string[] = [];
  await page.route("**/api/v1/log-entries?*", (route) => {
    const { search, searchParams } = new URL(route.request().url());
    asked.push(search);
    const found = entries.filter(({ action }) =>
      action.startsWith(searchParams.get("kind") ?? ""),
    );
    return route.fulfill({
      json: { entries: searchParams.has("search") ? [] : found },
    });
  });
  await page.route("**/api/v1/log-entries", (route) =>
    route.fulfill({ json: { entries } }),
  );
  await page.route("**/api/v1/log-entries/*", (route) =>
    route.fulfill({
      json: entries.find(({ id }) => route.request().url().endsWith(`/${id}`)),
    }),
  );
  return asked;
}

test.describe("without the role", () => {
  test.use({ storageState: signedIn });
  test("nobody else reads the log", async ({ page }) => {
    await page.goto("/log");
    await expect(title(page)).toHaveText("This page is not for you");
    expect((await page.request.get("/api/v1/log-entries")).status()).toBe(403);
  });
});

test("what somebody does is in the log", async ({ page }) => {
  await page.goto("/");
  await page
    .getByRole("navigation", { name: "Main navigation" })
    .getByRole("link", { name: "Audit log" })
    .click();
  await expect(title(page)).toHaveText("Audit log");
  // The person was invited, or made an administrator, before the tests began.
  await rows(page).first().click();
  await expect(page.locator("section")).toContainText(
    "in the chain of the log",
  );
});

test("the filters are in the address and survive a choice", async ({
  page,
}) => {
  const asked = await pretend(page);
  await page.goto("/log");
  await expect(rows(page)).toHaveCount(3);
  await page.getByLabel("What it is about").click();
  await page.getByRole("option", { name: "Requests", exact: true }).click();
  await expect(rows(page)).toHaveCount(1);
  await page.getByLabel("From", { exact: true }).fill("2027-03-01");
  await expect(page).toHaveURL("/log?kind=request&since=2027-03-01");
  await expect.poll(() => asked.at(-1)).toBe("?kind=request&since=2027-03-01");
  await rows(page).first().click();
  await expect(title(page)).toHaveText("Request approved");
  await expect(page).toHaveURL("/log/104?kind=request&since=2027-03-01");
  await page.reload();
  await expect(page.getByLabel("From", { exact: true })).toHaveValue(
    "2027-03-01",
  );
  await expect(title(page)).toHaveText("Request approved");
  // The search leaves the other filters alone.
  await page.getByRole("searchbox").fill("nobody");
  await expect(page.locator("main")).toContainText("Nothing matches.");
  await expect(page).toHaveURL(
    "/log/104?kind=request&since=2027-03-01&search=nobody",
  );
  await page.getByRole("searchbox").fill("");
  await page.getByLabel("What it is about").click();
  await page.getByRole("option", { name: "Everything" }).click();
  await expect(page).toHaveURL("/log/104?since=2027-03-01");
});

test("nonsense in the address counts as missing", async ({ page }) => {
  const asked = await pretend(page);
  for (const query of [
    "kind=x&since=yesterday&until=1",
    "kind=toString&since=2027-02-30",
  ]) {
    await page.goto(`/log?${query}`);
    await expect(rows(page)).toHaveCount(3);
    expect(asked).toEqual([]);
  }
});

test("an entry shows who, whom, and what was different", async ({ page }) => {
  await pretend(page);
  await page.goto("/log/103");
  const detail = page.locator("section");
  for (const text of [
    "Before: Jane Doe",
    "After: Max Boss",
    "Before: No",
    "After: Yes",
    "Name and Description",
    "After: None",
    "Before: No limit",
    "After: For at most 90 days",
    "not part of the chain",
  ])
    await expect(detail).toContainText(text);
  await expect(detail).not.toContainText("Manager");
  await page.goto("/log/105");
  await expect(detail).toContainText("The portal itself");
  await expect(detail).toContainText("Its last day is over");
  await expect(detail).toContainText("Position 104");
  await page.goto("/log/104");
  await expect(detail).toContainText("Jane Doe");
});

test("an entry that does not exist is explained", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 404/);
  await page.goto("/log/999999");
  await expect(page.locator("section").getByRole("alert")).toBeVisible();
});

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`looks right: ${language}, ${colorScheme}`, async ({ page }) => {
      await page.addInitScript((language) => {
        localStorage.setItem("language", language);
      }, language);
      await page.emulateMedia({ colorScheme });
      await pretend(page);
      for (const [name, path] of Object.entries({
        list: "/log",
        ended: "/log/105",
        decided: "/log/104",
        changed: "/log/103",
        empty: "/log?search=x",
      })) {
        await page.goto(path);
        await expect(title(page)).toBeVisible();
        await expect(rows(page)).toHaveCount(name === "empty" ? 0 : 3);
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
          await shot(
            page,
            `log-${name}-${language}-${colorScheme}-${String(width)}`,
          );
        }
        const { violations } = await new AxeBuilder({ page }).analyze();
        expect(violations).toEqual([]);
      }
    });
  }
}
