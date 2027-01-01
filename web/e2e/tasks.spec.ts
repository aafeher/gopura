// What people do by hand in applications that the portal cannot reach.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { link, message } from "./mail";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Schemas = components["schemas"];

test.use({ storageState: signedIn });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const title = (page: Page) => page.getByRole("heading", { level: 1 });
const dialog = (page: Page) => page.getByRole("dialog");
const rows = (page: Page) => page.locator("main ul > li");
const field = (page: Page, label: string) =>
  page.getByRole("textbox", { name: label, exact: true }).first();
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
const task = (
  number: number,
  kind: Schemas["Task"]["kind"],
  username: string,
  displayName: string,
): Schemas["Task"] => ({
  id: id(number),
  kind,
  since: "2027-01-01T10:00:00Z",
  person: { id: id(number + 10), username, displayName },
  application: { id: id(30), name: { en: "Archive", hu: "Irattár" } },
  role: { id: id(31), name: { en: "Reader", hu: "Olvasó" } },
  url: "https://archive.test/",
});

/** Answers in the place of the portal. A task that is done is gone. */
async function pretend(page: Page, closed: string[] = []) {
  let tasks = [
    task(1, "give", "anna", "Anna Kovács-Szentgyörgyi"),
    task(2, "take", "bela", "Béla Kiss"),
  ];
  const done: string[] = [];
  await page.route("**/api/v1/tasks", (route) =>
    route.fulfill({ json: { tasks } }),
  );
  await page.route("**/api/v1/tasks/*/completion", (route) => {
    const wanted = tasks.find((one) => route.request().url().includes(one.id));
    if (!wanted) return route.fulfill({ status: 404 });
    tasks = tasks.filter((one) => one !== wanted);
    if (closed.includes(wanted.id))
      return route.fulfill({
        status: 409,
        contentType: "application/problem+json",
        body: JSON.stringify({ code: "task.closed", status: 409 }),
      });
    done.push(wanted.id);
    return route.fulfill({ status: 204 });
  });
  return done;
}

test("access is set up by hand", async ({ page, browser, baseURL }) => {
  const headers = { Origin: baseURL ?? "" };
  const administrator = await browser.newContext({
    storageState: administratorSession,
  });
  const decides = await administrator.newPage();
  const key = `archive-${randomUUID().slice(0, 8)}`;
  await decides.goto("/applications/add");
  await expect(field(decides, "Redirect addresses")).toBeVisible();
  await decides.getByRole("radio", { name: "Somebody sets it up" }).check();
  await expect(field(decides, "Redirect addresses")).toBeHidden();
  await expect(decides.getByText("For old applications")).toBeHidden();
  await field(decides, "Key").fill(key);
  await field(decides, "Name (English)").fill(key);
  await field(decides, "Address").fill("https://archive.test/");
  const role = decides.getByRole("group", { name: "Role 1", exact: true });
  await role.getByLabel("Key", { exact: true }).fill("reader");
  await role.getByLabel("Name (English)").fill("Reader");
  await decides
    .getByRole("button", { name: "Add the application", exact: true })
    .click();
  await expect(
    decides.getByRole("heading", { level: 2, name: key }),
  ).toBeVisible();
  await expect(
    decides.getByText("Somebody sets the access up in the application by hand"),
  ).toBeVisible();
  await expect(decides.getByText("Client ID")).toBeHidden();
  await expect(decides.getByText("being set up")).toBeHidden();

  const application = new URL(decides.url()).pathname.split("/").at(-1) ?? "";
  const details = await administrator.request.get(
    `/api/v1/applications/${application}`,
  );
  const { roles } = (await details.json()) as Schemas["ApplicationDetails"];
  const asked = await page.request.post("/api/v1/access-requests", {
    headers,
    data: {
      roleId: roles[0]?.id,
      reason: "Contracts",
      lastDay: new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
        .toISOString()
        .slice(0, 10),
    },
  });
  const { id: request } = (await asked.json()) as Schemas["AccessRequest"];
  const approved = await administrator.request.post(
    `/api/v1/access-requests/${request}/decision`,
    { headers, data: { step: 1, result: "approve" } },
  );
  expect(approved.status()).toBe(204);

  // It is approved, but the person cannot use it yet.
  await page.goto("/access");
  const mine = page.getByRole("listitem").filter({ hasText: key }).first();
  await expect(mine).toContainText("Being set up");

  const told = await message(
    "first@example.org",
    `To do by hand: access to ${key}`,
  );
  await decides.goto(link(told));
  await expect(title(decides)).toHaveText("Tasks");
  const row = rows(decides).filter({ hasText: key });
  await expect(row).toContainText("Give the role Reader");
  await expect(row.getByRole("link", { name: `Open ${key}` })).toHaveAttribute(
    "href",
    "https://archive.test/",
  );
  await row.getByRole("button", { name: /^Done: / }).click();
  await expect(dialog(decides)).toContainText(`if it is done in ${key}`);
  await dialog(decides)
    .getByRole("button", { name: "Yes, it is done" })
    .click();
  await expect(row).toHaveCount(0);
  await expect(
    decides.getByRole("status").filter({ hasText: "Noted as done." }),
  ).toBeVisible();
  await expect(title(decides)).toBeFocused();

  await page.reload();
  await expect(mine).toBeVisible();
  await expect(mine).not.toContainText("Being set up");
  await administrator.close();
});

test("somebody else was faster", async ({ page, problems }) => {
  problems.allow(/status of 409/);
  const done = await pretend(page, [id(1)]);
  await page.goto("/");
  await expect(
    nav(page).getByRole("link", { name: "2 tasks are waiting" }),
  ).toBeVisible();
  await page
    .locator("main")
    .getByRole("link", { name: /^Tasks/ })
    .click();
  await expect(rows(page)).toHaveCount(2);

  await page.getByRole("button", { name: /^Done: Anna/ }).click();
  await dialog(page).getByRole("button", { name: "Yes, it is done" }).click();
  await expect(rows(page)).toHaveCount(1);
  await expect(
    page.getByRole("status").filter({ hasText: "somebody else was faster" }),
  ).toBeVisible();
  await expect(title(page)).toBeFocused();

  await page.getByRole("button", { name: /^Done: Béla/ }).click();
  await expect(dialog(page)).toContainText(
    "Is the role Reader of Béla Kiss gone?",
  );
  await page.keyboard.press("Escape");
  expect(done).toEqual([]);
  await page.getByRole("button", { name: /^Done: Béla/ }).click();
  await dialog(page).getByRole("button", { name: "Yes, it is done" }).click();
  await expect(page.getByText("Nothing has to be done by hand.")).toBeVisible();
  await expect(title(page)).toBeFocused();
  expect(done).toEqual([id(2)]);
});

test("the answer gets lost", async ({ page, problems }) => {
  problems.allow(/ERR_FAILED/);
  await pretend(page);
  await page.goto("/tasks");
  await expect(rows(page)).toHaveCount(2);
  await page.route("**/api/v1/tasks/*/completion", (route) => route.abort());
  await page.route("**/api/v1/tasks", (route) =>
    route.fulfill({
      json: { tasks: [task(2, "take", "bela", "Béla Kiss")] },
    }),
  );
  await page.getByRole("button", { name: /^Done: Anna/ }).click();
  await dialog(page).getByRole("button", { name: "Yes, it is done" }).click();
  await expect(rows(page)).toHaveCount(1);
  await expect(dialog(page)).toHaveCount(0);
  await expect(
    page.getByRole("status").filter({ hasText: "not in the list any more" }),
  ).toBeVisible();
  await expect(title(page)).toBeFocused();
});

test("a failure leaves the task where it is", async ({ page, problems }) => {
  problems.allow(/status of 503/);
  await pretend(page);
  await page.route("**/api/v1/tasks/*/completion", (route) =>
    route.fulfill({ status: 503 }),
  );
  await page.goto("/tasks");
  await page.getByRole("button", { name: /^Done: Anna/ }).click();
  await dialog(page).getByRole("button", { name: "Yes, it is done" }).click();
  await expect(dialog(page).getByRole("alert")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(rows(page)).toHaveCount(2);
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
      const views = { home: "/", list: "/tasks", question: "/tasks" };
      for (const [name, path] of Object.entries(views)) {
        await page.goto(path);
        if (name === "home")
          await expect(page.locator("main a[href='/tasks']")).toBeVisible();
        else await expect(rows(page)).toHaveCount(2);
        if (name === "question") {
          await rows(page).nth(1).getByRole("button").click();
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
              path: `${process.env["SHOTS"]}/tasks-${name}-${language}-${colorScheme}-${String(width)}.png`,
            });
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      }
    });
  }
}
