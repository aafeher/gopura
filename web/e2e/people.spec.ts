// The list of people and the invitation, up to the first sign-in of the person who got it.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Browser, Page } from "@playwright/test";

import { link, message, received } from "./mail";
import { administratorSession, password, signedIn } from "./people";
import { expect, test } from "./test";
import { totp } from "./totp";

test.use({ storageState: administratorSession });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const field = (page: Page, name: string) =>
  page.getByRole("textbox", { name, exact: true });
const send = (page: Page) =>
  page.getByRole("button", { name: "Send the invitation", exact: true });
const search = (page: Page) => page.getByRole("searchbox");
const shot = async (page: Page, name: string) => {
  if (process.env["SHOTS"])
    await page.screenshot({ path: `${process.env["SHOTS"]}/${name}.png` });
};

async function invite(page: Page) {
  const username = `eva-${randomUUID().slice(0, 8)}`;
  const address = `${username}@example.org`;
  await page.goto("/people");
  await page.getByRole("link", { name: "Invite somebody" }).click();
  await field(page, "Given name").fill("Éva");
  await field(page, "Family name").fill("Szűcs");
  await field(page, "Email address").fill(address);
  await field(page, "Username").fill(username);
  await send(page).click();
  await expect(page.getByRole("heading", { name: "Éva Szűcs" })).toBeFocused();
  await expect(page.getByText(/^\s*Sent on /)).toBeVisible();
  return { username, address };
}

/** A browser of somebody else, who is not signed in. */
async function stranger(browser: Browser) {
  const context = await browser.newContext({
    storageState: { cookies: [], origins: [] },
  });
  return context.newPage();
}

test("whoever is not an administrator sees nothing of it", async ({
  browser,
}) => {
  const page = await (
    await browser.newContext({ storageState: signedIn })
  ).newPage();
  const asked: string[] = [];
  page.on("request", (request) => asked.push(new URL(request.url()).pathname));
  for (const path of ["/people", "/people/invite", `/people/${randomUUID()}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "This page is not for you",
    );
    await expect(page).toHaveTitle("This page is not for you – Gopura");
  }
  await expect(nav(page).getByRole("link", { name: "Settings" })).toBeVisible();
  await expect(nav(page).getByRole("link", { name: "People" })).toHaveCount(0);
  expect(asked.filter((path) => path.startsWith("/api/v1/people"))).toEqual([]);
  expect((await page.request.get("/api/v1/people")).status()).toBe(403);
});

test("somebody is invited, sets up the account and signs in", async ({
  page,
  browser,
}) => {
  const { username, address } = await invite(page);
  await expect(
    page.getByText("Invited", { exact: true }).first(),
  ).toBeVisible();
  const guest = await stranger(browser);
  await guest.goto(link(await message(address)));
  await guest.locator("a[href*=action-token]").click();
  const secret = await guest.locator("#totpSecret").inputValue();
  await guest.locator("#totp").fill(totp(secret));
  await guest.locator("[type=submit]:visible").first().click();
  await guest.locator("#password-new").fill(password);
  await guest.locator("#password-confirm").fill(password);
  await guest.locator("[type=submit]:visible").first().click();
  // The last page leads to the portal, and there the person signs in.
  await guest.getByRole("link", { name: "Back to the application" }).click();
  await guest.locator("#username").fill(username);
  await guest.locator("#password").fill(password);
  await guest.locator("[type=submit]:visible").first().click();
  await guest.locator("#otp").fill(totp(secret));
  await guest.locator("[type=submit]:visible").first().click();
  await expect(guest.getByRole("heading", { name: "Home" })).toBeVisible();

  await page.reload();
  await expect(page.getByText("Active", { exact: true })).toBeVisible();
  await expect(
    page.getByRole("button", { name: "Send the invitation again" }),
  ).toHaveCount(0);
});

test("an invitation that is sent again replaces the earlier one", async ({
  page,
  browser,
}) => {
  const { address } = await invite(page);
  const earlier = link(await message(address));
  await page.getByRole("button", { name: "Send the invitation again" }).click();
  await expect(page.getByRole("status")).toContainText([
    "A new invitation is on its way.",
  ]);
  await expect.poll(async () => (await received(address)).length).toBe(2);
  const guest = await stranger(browser);
  await guest.goto(earlier);
  await expect(guest.locator("a[href*=action-token]")).toHaveCount(0);
  await guest.goto(link(await message(address)));
  await expect(guest.locator("a[href*=action-token]")).toBeVisible();
});

test("the form says what is wrong, at the field", async ({
  page,
  problems,
}) => {
  problems.allow(/status of (409|422)/);
  await page.goto("/people/invite");
  await send(page).click();
  await expect(field(page, "Given name")).toBeFocused();
  await expect(field(page, "Given name")).toHaveAccessibleDescription(
    /^Enter a name\./,
  );
  await expect(page.locator("[aria-invalid=true]")).toHaveCount(4);
  await field(page, "Given name").fill("Dóra");
  await field(page, "Family name").fill("Nagy");
  await field(page, "Email address").fill("dora@example.org");
  await field(page, "Username").fill("First");
  await page.keyboard.press("Control+Enter");
  await expect(field(page, "Username")).toBeFocused();
  await expect(field(page, "Username")).toHaveAccessibleDescription(
    /already has this username/,
  );
  await expect(page.locator("[aria-invalid=true]")).toHaveCount(1);
  await field(page, "Username").fill(`dora-${randomUUID().slice(0, 8)}`);
  await field(page, "Email address").fill("first@example.org");
  await send(page).click();
  await expect(field(page, "Email address")).toBeFocused();
  await expect(field(page, "Email address")).toHaveAccessibleDescription(
    /already has this email address/,
  );
});

const people = [
  ["Ágnes Kovács-Szentgyörgyi", "agnes", "active", true],
  ["Bartholomew Montgomery-Featherstonehaugh", "bartholomew", "invited", false],
  ["Cecil Barna", "cecil", "active", false],
  ["Dóra Nagy", "dora", "invited", false],
  ["Emil Varga", "emil", "invited", false],
].map(([displayName, username, status, administrator], index) => ({
  id: `0194d3a0-0000-7000-8000-00000000000${String(index)}`,
  displayName,
  username,
  email: `${String(username)}@example.org`,
  status,
  administrator,
  // Bartholomew has a valid one, the one of Dóra has expired, and the one of Emil was not sent.
  ...(index === 1 && {
    invitation: {
      sentAt: "2026-12-28T09:30:00Z",
      expiresAt: "2099-01-01T09:30:00Z",
    },
  }),
  ...(index === 3 && {
    invitation: {
      sentAt: "2026-01-05T09:30:00Z",
      expiresAt: "2026-01-08T09:30:00Z",
    },
  }),
}));

/** Answers in the place of the portal. */
async function pretend(page: Page, canInvite = true) {
  await page.route("**/api/v1/people*", (route) => {
    const query = new URL(route.request().url()).searchParams;
    const found = people.filter(({ username }) =>
      String(username).includes(query.get("search") ?? ""),
    );
    const body = query.has("cursor")
      ? { people: found.slice(3), canInvite }
      : {
          people: found.slice(0, 3),
          canInvite,
          ...(found.length > 3 && { next: "more" }),
        };
    return route.fulfill({ json: body });
  });
  await page.route("**/api/v1/people/*", (route) =>
    route.fulfill({
      json: people.find(({ id }) => route.request().url().endsWith(id)),
    }),
  );
}

const rows = (page: Page) => page.locator("main li a");

test("the list works with the keyboard alone", async ({ page }) => {
  await pretend(page);
  await page.goto("/people");
  await expect(rows(page)).toHaveCount(3);
  await page.getByRole("button", { name: "Show more" }).focus();
  await page.keyboard.press("Enter");
  await expect(rows(page)).toHaveCount(5);
  await expect(rows(page).nth(3)).toBeFocused();
  await page.keyboard.press("k");
  await expect(rows(page).nth(2)).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(rows(page).nth(1)).toBeFocused();
  await page.keyboard.press("j");
  await page.keyboard.press("Enter");
  await expect(
    page.getByRole("heading", { level: 2, name: "Cecil Barna" }),
  ).toBeFocused();
  await expect(rows(page).nth(2)).toHaveAttribute("aria-current", "true");
  await expect(nav(page).getByRole("link", { name: "People" })).toHaveClass(
    /text-accent/,
  );
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL("/people");
  await expect(rows(page).nth(2)).toBeFocused();

  await page.keyboard.press("/");
  await expect(search(page)).toBeFocused();
  await page.keyboard.type("dora");
  await expect(page).toHaveURL("/people?search=dora");
  await expect(rows(page)).toHaveCount(1);
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(page).toHaveURL(/\/people\/[^/]+\?search=dora$/);
  await expect(
    page.getByText(/link in the invitation has expired/),
  ).toBeVisible();
  // The address is enough to come back to the same view.
  await page.reload();
  await expect(search(page)).toHaveValue("dora");
  await expect(rows(page)).toHaveCount(1);
  await search(page).fill("nobody");
  await expect(page.getByText(/Nobody matches this search/)).toBeVisible();
});

test("on a small screen the list and the detail are two steps", async ({
  page,
}) => {
  await pretend(page);
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto("/people");
  expect(await nav(page).locator("a:visible, button:visible").count()).toBe(5);
  await rows(page).nth(1).click();
  await expect(rows(page).nth(1)).toBeHidden();
  await expect(page.getByRole("heading", { level: 2 })).toBeInViewport();
  await page.getByRole("link", { name: "Back to the list" }).click();
  await expect(rows(page).nth(1)).toBeFocused();
  await expect(page.getByRole("heading", { level: 2 })).toHaveCount(0);
});

test("without a mail server nobody can be invited, and the page says why", async ({
  page,
}) => {
  await pretend(page, false);
  await page.goto("/people");
  await expect(page.getByText(/has no mail server yet/)).toBeVisible();
  await expect(page.getByRole("link", { name: "Invite somebody" })).toHaveCount(
    0,
  );
  await page.goto("/people/invite");
  await expect(page.locator("form")).toHaveCount(0);
  await page.goto(`/people/${people[4]?.id ?? ""}`);
  await expect(page.getByText(/could not be sent/)).toBeVisible();
  await expect(page.getByRole("button", { name: /again/ })).toHaveCount(0);
});

test("nobody has to wait for the sending", async ({ page, problems }) => {
  problems.allow(/status of 503/);
  await pretend(page);
  let answer = () => {};
  await page.route("**/api/v1/people", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await new Promise<void>((resolve) => (answer = resolve));
    return route.fulfill(
      failing
        ? {
            status: 503,
            contentType: "application/problem+json",
            json: { status: 503, title: "", code: "sign_in.unavailable" },
          }
        : { status: 201, json: people[1] },
    );
  });
  let failing = false;
  for (failing of [false, true]) {
    await page.goto("/people/invite");
    await field(page, "Given name").fill("Éva");
    await field(page, "Family name").fill("Szűcs");
    const asked = page.waitForRequest((request) => request.method() === "POST");
    await send(page).click();
    await asked;
    await nav(page).getByRole("link", { name: "Settings" }).click();
    const answered = page.waitForResponse(
      (response) => response.request().method() === "POST",
    );
    answer();
    await answered;
    if (failing) {
      await expect(
        page.getByText("Éva Szűcs was not invited", { exact: true }),
      ).toBeVisible();
      const message = page.getByRole("button", { name: "Close" });
      await expect(message).toBeInViewport({ ratio: 1 });
      await page.waitForTimeout(5500); // It does not go away by itself.
      await shot(page, "people-toast");
      await page.setViewportSize({ width: 390, height: 844 });
      await shot(page, "people-toast-390");
      const bar = await nav(page).boundingBox();
      const card = await page
        .getByRole("listitem")
        .filter({ hasText: "Éva Szűcs was not invited" })
        .boundingBox();
      expect((card?.y ?? 999) + (card?.height ?? 0)).toBeLessThan(bar?.y ?? 0);
      await message.click();
      await expect(message).toBeHidden();
    } else await page.waitForTimeout(500);
    await expect(page).toHaveURL("/settings");
  }
});

test("a second failure to send is said too", async ({ page }) => {
  await pretend(page);
  const emil = people[4];
  await page.route("**/api/v1/people/*/invitation", (route) =>
    route.fulfill({ json: emil }),
  );
  await page.goto(`/people/${emil?.id ?? ""}`);
  await page.getByRole("button", { name: "Send the invitation again" }).click();
  await expect(page.getByRole("alert")).toContainText([
    "That did not work either.",
  ]);
});

test("a failure offers another try", async ({ page, problems }) => {
  problems.allow(/status of (404|500)/);
  await page.route("**/api/v1/people*", (route) =>
    route.fulfill({ status: 500, body: "" }),
  );
  await page.goto("/people");
  await expect(page.getByRole("alert")).toContainText("Something went wrong");
  await shot(page, "people-failed");
  await pretend(page);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(rows(page)).toHaveCount(3);
  await page.unrouteAll();
  await page.goto(`/people/${randomUUID()}`);
  await expect(page.getByRole("alert")).toContainText("does not exist");
});

for (const language of ["en", "hu"] as const)
  for (const colorScheme of ["dark", "light"] as const)
    test(`looks right: ${language}, ${colorScheme}`, async ({
      page,
      problems,
    }) => {
      problems.allow(/status of 422/);
      await page.addInitScript((language) => {
        localStorage.setItem("language", language);
      }, language);
      await page.emulateMedia({ colorScheme });
      await pretend(page);
      await page.route("**/api/v1/people", (route) =>
        route.request().method() === "POST"
          ? route.continue()
          : route.fallback(),
      );
      const views = {
        list: "/people",
        invited: `/people/${people[1]?.id ?? ""}`,
        "not-sent": `/people/${people[4]?.id ?? ""}`,
        form: "/people/invite",
      };
      for (const [name, path] of Object.entries(views)) {
        await page.goto(path);
        await expect(page.locator("[data-title]").last()).toBeVisible();
        await expect(rows(page)).toHaveCount(3);
        if (name === "form") {
          await page.locator("[type=submit]").click();
          await expect(page.locator("[aria-invalid=true]")).toHaveCount(4);
        }
        for (const width of [1440, 1024, 390, 320]) {
          await page.setViewportSize({ width, height: 800 });
          expect(
            await page.evaluate(
              () => document.documentElement.scrollWidth - innerWidth,
            ),
            `${name} at ${String(width)} px`,
          ).toBeLessThanOrEqual(0);
          await shot(
            page,
            `people-${name}-${language}-${colorScheme}-${String(width)}`,
          );
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      }
    });
