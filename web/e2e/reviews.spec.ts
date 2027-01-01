// Whoever confirms the access to an application: row by row, keep or remove.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { link, message } from "./mail";
import {
  administratorSession,
  person as account,
  signedIn,
  signIn,
} from "./people";
import { expect, settled, test } from "./test";

type Schemas = components["schemas"];

test.use({ storageState: signedIn });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const title = (page: Page) => page.locator("[data-title]").last();
const dialog = (page: Page) => page.getByRole("dialog");
const button = (page: Page, name: string) =>
  page.locator("section").getByRole("button", { name, exact: true });
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
const person = (number: number, username: string, displayName: string) => ({
  id: id(number),
  username,
  displayName,
});
const today = "2027-03-10";
const item = (
  number: number,
  who: Schemas["PersonName"],
  more: Partial<Schemas["ReviewItem"]> = {},
): Schemas["ReviewItem"] => ({
  assignmentId: id(number),
  person: who,
  role: { id: id(20), name: { en: "Reader", hu: "Olvasó" } },
  since: "2027-01-01T10:00:00Z",
  lastDay: "2027-12-31",
  mayDecide: true,
  ...more,
});
const items = (): Schemas["ReviewItem"][] => [
  item(31, person(41, "anna", "Anna Kovács-Szentgyörgyi")),
  item(32, person(42, "bela", "Béla Kiss"), {
    result: "keep",
    by: person(50, "olga", "Olga Owner"),
    decidedAt: "2027-03-08T10:00:00Z",
  }),
  item(33, person(43, "ida", "Ida Third"), { mayDecide: false }),
  item(34, person(44, "max", "Max Other")),
];

/** Answers in the place of the portal. */
async function pretend(
  page: Page,
  rows = items(),
  more: Partial<Schemas["ReviewDetails"]> = {},
) {
  const decisions: string[] = [];
  const review = (): Schemas["ReviewDetails"] => ({
    id: id(1),
    application: { id: id(10), name: { en: "Wiki", hu: "Tudástár" } },
    firstDay: "2027-03-01",
    lastDay: "2027-03-22",
    closed: false,
    today,
    total: rows.length,
    decided: rows.filter(({ result }) => result).length,
    waiting: rows.filter(({ result, mayDecide }) => !result && mayDecide)
      .length,
    items: rows,
    ...more,
  });
  await page.route("**/api/v1/reviews", (route) => {
    const summary: Partial<Schemas["ReviewDetails"]> = review();
    delete summary.items;
    delete summary.today;
    return route.fulfill({
      json: { today, reviews: summary.closed ? [] : [summary] },
    });
  });
  await page.route(`**/api/v1/reviews/${id(1)}`, (route) =>
    route.fulfill({ json: review() }),
  );
  await page.route("**/api/v1/reviews/*/items/*/decision", (route) => {
    const { result } = route
      .request()
      .postDataJSON() as Schemas["ReviewDecision"];
    const row = rows.find(({ assignmentId }) =>
      route.request().url().includes(assignmentId),
    );
    if (!row) return route.fulfill({ status: 404 });
    decisions.push(`${row.person.username} ${result}`);
    row.result = result;
    row.by = person(50, "olga", "Olga Owner");
    row.decidedAt = "2027-03-10T10:00:00Z";
    return route.fulfill({ status: 204 });
  });
  return decisions;
}

test("an access is reviewed, and removed", async ({ browser, baseURL }) => {
  // Whoever loses an access is signed out. So it cannot be the person that the tests share.
  const page = await (
    await browser.newContext({ storageState: { cookies: [], origins: [] } })
  ).newPage();
  await signIn(page, (await account()).username);
  const headers = { Origin: baseURL ?? "" };
  const administrator = await browser.newContext({
    storageState: administratorSession,
  });
  const key = `tea-${randomUUID().slice(0, 8)}`;
  const added = await administrator.request.post("/api/v1/applications", {
    headers,
    data: {
      key,
      name: { en: key },
      url: "https://tea.test/",
      redirectUris: ["https://tea.test/callback"],
      roles: [
        {
          key: "member",
          name: { en: "Member" },
          requestable: true,
          critical: false,
          approvers: [{ kind: "application_owner" }],
        },
      ],
      reviewMonths: 6,
    },
  });
  expect(added.status()).toBe(201);
  const { id: application, roles } =
    (await added.json()) as Schemas["ApplicationDetails"];
  const asked = await page.request.post("/api/v1/access-requests", {
    headers,
    data: {
      roleId: roles[0]?.id,
      reason: "Tea",
      lastDay: new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
        .toISOString()
        .slice(0, 10),
    },
  });
  const { id: request } = (await asked.json()) as Schemas["AccessRequest"];
  const decides = await administrator.newPage();
  await decides.goto(`/applications/${application}`);

  // Nobody has access yet, so there is nothing to ask about.
  await expect(decides.getByText("Every 6 months, next on")).toBeVisible();
  await button(decides, "Review now").click();
  await dialog(decides).getByRole("button", { name: "Review now" }).click();
  await expect(dialog(decides).getByRole("alert")).toContainText(
    "There is nothing to review.",
  );
  await decides.keyboard.press("Escape");

  const approved = await administrator.request.post(
    `/api/v1/access-requests/${request}/decision`,
    { headers, data: { step: 1, result: "approve" } },
  );
  expect(approved.status()).toBe(204);
  await button(decides, "Review now").click();
  await dialog(decides).getByRole("button", { name: "Review now" }).click();
  await expect(
    decides.getByRole("heading", { name: "Review of the access" }),
  ).toBeFocused();
  await expect(
    decides.getByRole("link", { name: "A review is open until" }),
  ).toBeVisible();

  const told = await message(
    "first@example.org",
    `Please review who has access to ${key}`,
  );
  expect(told.Subject + told.HTML + told.Text).not.toMatch(/keycloak/i);
  await decides.goto(link(told));
  await expect(title(decides)).toHaveText(`Access to ${key}`);
  await decides.getByRole("button", { name: /^Remove: / }).click();
  await expect(dialog(decides)).toContainText("The access ends at once.");
  await dialog(decides).getByRole("button", { name: "Remove" }).click();
  await expect(decides.getByText("Removed by")).toBeVisible();
  await expect(decides.getByText("This review is closed.")).toBeVisible();
  await expect(title(decides)).toBeFocused();
  await administrator.close();

  await page.goto("/access");
  await expect(nav(page)).toBeVisible();
  await expect(
    page.getByRole("region", { name: "My access" }).getByText(key),
  ).toBeHidden();
  await page.context().close();
});

test("one row after the other", async ({ page }) => {
  const decisions = await pretend(page);
  await page.goto("/reviews");
  await expect(
    nav(page).getByRole("link", { name: "Reviews, 2 open decisions" }),
  ).toBeVisible();
  await page.locator("main li a[data-entry]").click();
  await expect(title(page)).toHaveText("Access to Wiki");
  await expect(page.getByRole("status").getByText("1 of 4")).toBeVisible();
  // Nobody decides about their own access, and not twice.
  await expect(
    page.getByText("The access of the owner. The administrators"),
  ).toBeVisible();
  await expect(page.getByText("Kept by Olga Owner")).toBeVisible();
  await expect(page.getByRole("button", { name: /^Keep: / })).toHaveCount(2);
  await settled(page);
  expect((await new AxeBuilder({ page }).analyze()).violations).toEqual([]);

  await page.getByRole("button", { name: /^Keep: Anna/ }).click();
  const last = page.getByRole("button", { name: /^Keep: Max/ });
  await expect(last).toBeFocused();
  await expect(page.getByRole("status").getByText("2 of 4")).toBeVisible();

  // To remove something asks first.
  await page.getByRole("button", { name: /^Remove: Max/ }).click();
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toBeHidden();
  expect(decisions).toEqual(["anna keep"]);
  await page.getByRole("button", { name: /^Remove: Max/ }).click();
  await expect(dialog(page)).toContainText("Remove the role Reader from Max");
  await dialog(page).getByRole("button", { name: "Remove" }).click();
  await expect(title(page)).toBeFocused();
  expect(decisions).toEqual(["anna keep", "max remove"]);
});

test("somebody else was faster", async ({ page, problems }) => {
  problems.allow(/409/);
  await pretend(page);
  await page.route("**/api/v1/reviews/*/items/*/decision", (route) =>
    route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "review.decided" },
    }),
  );
  await page.goto(`/reviews/${id(1)}`);
  await page.getByRole("button", { name: /^Keep: Anna/ }).click();
  await expect(
    page.getByRole("alert").getByText("Somebody has just decided"),
  ).toBeVisible();
});

test("a row that somebody else was faster with leaves its reason", async ({
  page,
  problems,
}) => {
  problems.allow(/409/);
  const rows = items();
  await pretend(page, rows);
  let gone = false;
  await page.route("**/api/v1/reviews/*/items/*/decision", (route) => {
    const at = rows.findIndex(({ assignmentId }) =>
      route.request().url().includes(assignmentId),
    );
    if (gone) rows.splice(at, 1);
    else
      rows.splice(at, 1, { ...rows[at], result: "keep" } as (typeof rows)[0]);
    return route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "review.decided" },
    });
  });
  await page.goto(`/reviews/${id(1)}`);
  await page.getByRole("button", { name: /^Keep: Anna/ }).click();
  const reason = page.getByRole("alert").getByText("Somebody has just decided");
  await expect(reason).toBeVisible();
  await expect(page.getByRole("button", { name: /^Keep: Max/ })).toBeFocused();
  // The access has ended, so the whole row is gone together with the question.
  gone = true;
  await page.getByRole("button", { name: /^Remove: Max/ }).click();
  await dialog(page).getByRole("button", { name: "Remove" }).click();
  await expect(dialog(page)).toHaveCount(0);
  await expect(page.getByText("Max Other")).toHaveCount(0);
  await expect(reason).toBeVisible();
  await expect(title(page)).toBeFocused();
});

test("whoever decides for the owner reads that", async ({ page }) => {
  await pretend(page, items(), { owner: person(50, "olga", "Olga Owner") });
  await page.goto(`/reviews/${id(1)}`);
  await expect(
    page.getByText("Olga Owner has to decide here as the owner"),
  ).toBeVisible();
  // Nobody takes the place of the owner about the access of the owner.
  await page.unrouteAll({ behavior: "wait" });
  const olga = person(50, "olga", "Olga Owner");
  await pretend(page, [item(31, olga)], { owner: olga });
  await page.reload();
  await expect(page.getByRole("button", { name: /^Keep: Olga/ })).toBeVisible();
  await expect(page.getByText("has to decide here as the owner")).toHaveCount(
    0,
  );
});

test("a closed review says what became of everything", async ({ page }) => {
  await pretend(
    page,
    [item(31, person(41, "anna", "Anna"), { result: "remove" })],
    {
      closed: true,
    },
  );
  await page.goto(`/reviews/${id(1)}`);
  await expect(page.getByText("This review is closed.")).toBeVisible();
  await expect(
    page.getByText("Ended, because nobody confirmed it"),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: /^Keep/ })).toHaveCount(0);
  await expect(page.getByText("No review waits for you.")).toBeVisible();
});

test("a review that is not theirs is not there", async ({ page, problems }) => {
  problems.allow(/404/);
  await page.goto(`/reviews/${id(1)}`);
  await expect(page.getByRole("alert")).toContainText("This does not exist");
});

test("the home page says that a review waits", async ({ page }) => {
  await pretend(page);
  await page.goto("/");
  const waiting = page.getByRole("region", { name: "Waits for your decision" });
  await waiting.getByRole("link", { name: /Access to Wiki/ }).click();
  await expect(page).toHaveURL(new RegExp(`/reviews/${id(1)}$`));
});

test("a phone has the reviews in the menu of the account", async ({ page }) => {
  await pretend(page);
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto("/");
  await nav(page).getByRole("button", { name: "Your account" }).click();
  await page.getByRole("menuitem", { name: "Reviews" }).click();
  await expect(page).toHaveURL(/\/reviews$/);
});

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`everything fits and is accessible: ${language}, ${colorScheme}`, async ({
      page,
    }) => {
      test.setTimeout(90_000);
      await page.emulateMedia({ colorScheme });
      await page.addInitScript((tag) => {
        localStorage.setItem("language", tag);
      }, language);
      await pretend(page, items(), {
        owner: person(50, "olga", "Olga Owner"),
      });
      const views = {
        home: "/",
        list: "/reviews",
        detail: `/reviews/${id(1)}`,
        remove: `/reviews/${id(1)}`,
      };
      for (const [name, path] of Object.entries(views)) {
        await page.goto(path);
        await expect(title(page)).toBeVisible();
        if (name !== "home")
          await expect(page.locator("main li")).toHaveCount(
            name === "list" ? 1 : 5,
          );
        if (name === "remove") {
          await page.locator("main section li button").nth(1).click();
          await expect(dialog(page)).toBeVisible();
        }
        for (const width of [1440, 1024, 390, 320]) {
          await page.setViewportSize({ width, height: 800 });
          await settled(page);
          expect(
            await page.evaluate(
              () => document.documentElement.scrollWidth - innerWidth,
            ),
            `${name} at ${String(width)} px`,
          ).toBeLessThanOrEqual(0);
          if (process.env["SHOTS"])
            await page.screenshot({
              path: `${process.env["SHOTS"]}/reviews-${name}-${language}-${colorScheme}-${String(width)}.png`,
              fullPage: name !== "remove",
            });
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      }
    });
  }
}
