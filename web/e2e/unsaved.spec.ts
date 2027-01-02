// Whoever leaves a form with something that is not saved is asked first.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession } from "./people";
import { expect, settled, test } from "./test";

test.use({ storageState: administratorSession });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const field = (page: Page, name: string) =>
  page.locator("form").getByLabel(name, { exact: true });
const question = (page: Page) =>
  page.getByRole("dialog", { name: "Discard what you entered?" });
const stay = (page: Page) =>
  question(page).getByRole("button", { name: "Back to the form" });
/** It has the focus first. */
const close = (page: Page) =>
  question(page).getByRole("button", { name: "Close", exact: true });
const discard = (page: Page) =>
  question(page).getByRole("button", { name: "Discard", exact: true });

const wiki: components["schemas"]["ApplicationDetails"] = {
  id: randomUUID(),
  key: "wiki",
  name: { en: "Wiki" },
  description: {},
  url: "https://wiki.test/",
  connection: "oidc",
  redirectUris: ["https://wiki.test/callback"],
  pkce: true,
  signatureAlgorithm: "ES256",
  status: "active",
  ready: true,
  issuer: "https://portal.test/auth/realms/gopura",
  version: "2026-12-30T10:00:00Z",
  roles: [
    {
      id: randomUUID(),
      key: "reader",
      name: { en: "Reader" },
      description: {},
      requestable: true,
      critical: false,
      approvers: [{ kind: "manager" }],
    },
  ],
  exclusions: [],
};
/** Answers in the place of the portal, with one application. */
async function pretend(page: Page) {
  await page.route("**/api/v1/applications", (route) =>
    route.fulfill({ json: { applications: [wiki] } }),
  );
  await page.route(`**/api/v1/applications/${wiki.id}`, (route) =>
    route.fulfill({ json: wiki }),
  );
}
const editing = `/applications/${wiki.id}/edit`;

test("a form with something unsaved is not left without a question", async ({
  page,
}) => {
  await pretend(page);
  await page.goto("/applications");
  await page.locator("main li a").click();
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await field(page, "Address").fill("https://typed.test/");

  const ways: [string, () => Promise<unknown>, RegExp][] = [
    [
      "the list",
      () => page.locator("main li a").click(),
      new RegExp(`/applications/${wiki.id}$`),
    ],
    [
      "Escape",
      async () => {
        await page.getByRole("link", { name: "Cancel" }).focus();
        await page.keyboard.press("Escape");
      },
      new RegExp(`/applications/${wiki.id}$`),
    ],
    [
      "Cancel",
      () => page.getByRole("link", { name: "Cancel" }).click(),
      new RegExp(`/applications/${wiki.id}$`),
    ],
    [
      "the navigation",
      () => nav(page).getByRole("link", { name: "Settings" }).click(),
      /\/settings$/,
    ],
    [
      "the palette",
      async () => {
        await page.keyboard.press("Control+K");
        await page.keyboard.type("settings");
        await page.keyboard.press("Enter");
      },
      /\/settings$/,
    ],
    [
      "the back button",
      () => page.goBack(),
      new RegExp(`/applications/${wiki.id}$`),
    ],
  ];
  for (const [name, leave, target] of ways) {
    await test.step(name, async () => {
      await leave();
      // Whoever just presses Enter loses nothing.
      await expect(close(page)).toBeFocused();
      await page.keyboard.press("Enter");
      await expect(question(page)).toHaveCount(0);
      await expect(page).toHaveURL(editing);
      await expect(field(page, "Address")).toHaveValue("https://typed.test/");

      await leave();
      await discard(page).click();
      await expect(page).toHaveURL(target);
      await expect(question(page)).toHaveCount(0);
      await expect(page.locator("[data-title]").last()).toBeFocused();

      await page.goto(`/applications/${wiki.id}`);
      await page.getByRole("link", { name: "Edit", exact: true }).click();
      await field(page, "Address").fill("https://typed.test/");
    });
  }
});

for (const stays of [true, false]) {
  test(`the back button does not get around the question: ${stays ? "stay" : "discard"}`, async ({
    page,
  }) => {
    await pretend(page);
    await page.goto("/settings");
    await nav(page).getByRole("link", { name: "Home" }).click();
    await nav(page).getByRole("link", { name: "Applications" }).click();
    await page.locator("main li a").click();
    await page.getByRole("link", { name: "Edit", exact: true }).click();
    await field(page, "Address").fill("https://typed.test/");
    for (let press = 0; press < 3; press++) {
      await page.evaluate(() => {
        history.back();
      });
      await expect(close(page)).toBeFocused();
      await page.waitForTimeout(200);
    }
    await (stays ? stay(page) : discard(page)).click();
    await expect(question(page)).toHaveCount(0);
    await page.waitForTimeout(300);
    await expect(question(page)).toHaveCount(0);
    if (!stays) {
      await expect(page).toHaveURL(`/applications/${wiki.id}`);
      await expect(
        page.getByRole("heading", { level: 2, name: "Wiki" }),
      ).toBeFocused();
      return;
    }
    await expect(field(page, "Address")).toHaveValue("https://typed.test/");
    await expect(page).toHaveURL(editing);
    // One step back is still one step back.
    await page.goBack();
    await discard(page).click();
    await expect(page).toHaveURL(`/applications/${wiki.id}`);
  });
}

test("a search that is still waiting does not keep somebody in the form", async ({
  page,
}) => {
  await pretend(page);
  await page.goto(editing);
  await field(page, "Address").fill("https://typed.test/");
  await page.getByRole("searchbox").fill("wi");
  await page.getByRole("link", { name: "Cancel" }).click();
  await page.waitForTimeout(400);
  await discard(page).click();
  await expect(page).toHaveURL(`/applications/${wiki.id}?search=wi`);
  await expect(page.locator("form")).toHaveCount(0);
});

test("nothing is asked if nothing would be lost", async ({ page }) => {
  await pretend(page);
  const { personId: me } = (await (
    await page.request.get("/api/v1/session")
  ).json()) as { personId: string };
  const forms: [string, string, string][] = [
    ["/applications/add", "Address", "https://wiki.test/"],
    [editing, "Description (English)", "Text"],
    [`/applications/${wiki.id}/roles/add`, "Name (English)", "Text"],
    [
      `/applications/${wiki.id}/roles/${wiki.roles[0]?.id ?? ""}`,
      "Description (English)",
      "Text",
    ],
    ["/people/invite", "Given name", "Text"],
    [`/people/${me}/edit`, "Given name", "Text"],
  ];
  for (const [path, label, text] of forms) {
    await test.step(path, async () => {
      await page.goto(path);
      const before = await field(page, label).first().inputValue();
      await field(page, label).first().fill(text);
      // The question works here, and what is typed and removed again does not count.
      await nav(page).getByRole("link", { name: "Settings" }).click();
      await stay(page).click();
      await expect(question(page)).toHaveCount(0);
      await field(page, label).first().fill(before);
      await nav(page).getByRole("link", { name: "Settings" }).click();
      await expect(page).toHaveURL("/settings");
    });
  }

  // The search beside the form leaves it as it is.
  await page.goto(editing);
  await field(page, "Address").fill("https://typed.test/");
  await page.getByRole("searchbox").fill("wi");
  await expect(page).toHaveURL(`${editing}?search=wi`);
  await expect(question(page)).toHaveCount(0);
  await expect(field(page, "Address")).toHaveValue("https://typed.test/");
});

test("a saved form is left without a question, a refused one is not", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 409/);
  await pretend(page);
  let refuse = true;
  let sent = 0;
  await page.route(`**/api/v1/applications/${wiki.id}`, (route) => {
    if (route.request().method() !== "PUT") return route.fallback();
    sent++;
    return refuse
      ? route.fulfill({
          status: 409,
          contentType: "application/problem+json",
          json: { status: 409, title: "", code: "application.changed" },
        })
      : route.fulfill({ json: wiki });
  });
  await page.goto(editing);
  await field(page, "Address").fill("https://typed.test/");
  await field(page, "Address").press("Control+Enter");
  await expect(page.locator("form").getByRole("alert")).toBeVisible();
  await page.getByRole("link", { name: "Cancel" }).click();
  await expect(close(page)).toBeFocused();
  // Neither the form behind the question nor the palette reacts.
  await page.keyboard.press("Control+Enter");
  await page.keyboard.press("Control+K");
  await expect(page.getByRole("dialog")).toHaveCount(1);
  await page.keyboard.press("Escape");
  await expect(question(page)).toHaveCount(0);
  await expect(page).toHaveURL(editing);
  expect(sent).toBe(1);

  refuse = false;
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await expect(page).toHaveURL(`/applications/${wiki.id}`);
  await expect(question(page)).toHaveCount(0);
});

test("signing out asks before it happens, and only once", async ({ page }) => {
  let signedOut = 0;
  await page.route("**/api/v1/session", (route) => {
    if (route.request().method() !== "DELETE") return route.fallback();
    signedOut++;
    return route.fulfill({ json: { everywhere: true } });
  });
  await page.goto("/people/invite");
  await field(page, "Given name").fill("Éva");
  const signOut = async () => {
    await nav(page).getByRole("button", { name: "Account" }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();
  };
  await signOut();
  await expect(close(page)).toBeFocused();
  // Nobody answers before the menu has disappeared.
  await expect(page.getByRole("menu")).toHaveCount(0);
  await stay(page).click();
  await expect(question(page)).toHaveCount(0);
  await expect(field(page, "Given name")).toHaveValue("Éva");
  await expect(
    nav(page).getByRole("button", { name: "Account" }),
  ).toBeFocused();
  expect(signedOut).toBe(0);
  await signOut();
  await discard(page).click();
  await expect(page).toHaveURL("/signed-out");
  await expect(question(page)).toHaveCount(0);
  expect(signedOut).toBe(1);
});

test("on a phone the focus returns to the menu that was left", async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/people/invite");
  await field(page, "Given name").fill("Éva");
  const account = nav(page).getByRole("button", { name: "Account" });
  await account.click();
  await page.getByRole("menuitem", { name: "Settings" }).click();
  await stay(page).click();
  await expect(question(page)).toHaveCount(0);
  await expect(account).toBeFocused();
});

test("the browser asks before it closes the page", async ({ page }) => {
  const asked: string[] = [];
  page.on("dialog", (dialog) => {
    asked.push(dialog.type());
    void dialog.accept();
  });
  await page.goto("/people/invite");
  // Browsers ask only if somebody has used the page.
  await field(page, "Given name").click();
  await page.reload();
  expect(asked).toEqual([]);
  await field(page, "Given name").click();
  await page.keyboard.type("Éva");
  await page.reload();
  expect(asked).toEqual(["beforeunload"]);
});

test("nothing stays of a session that is over", async ({ page, problems }) => {
  problems.allow(/status of 401/);
  const asked: string[] = [];
  page.on("dialog", (dialog) => {
    asked.push(dialog.type());
    void dialog.dismiss();
  });
  let state = "open";
  let signedOut = 0;
  await page.route("**/api/v1/session", async (route) => {
    if (route.request().method() === "DELETE") {
      signedOut++;
      return route.fulfill({ json: { everywhere: true } });
    }
    if (state === "open") return route.fallback();
    if (state === "ended")
      return route.fulfill({
        status: 401,
        contentType: "application/problem+json",
        json: { status: 401, title: "", code: "session.missing" },
      });
    const answer = await route.fetch();
    return route.fulfill({
      json: { ...((await answer.json()) as object), personId: randomUUID() },
    });
  });
  const look = () =>
    page.evaluate(() => document.dispatchEvent(new Event("visibilitychange")));
  await page.goto("/people/invite");
  await field(page, "Given name").click();
  await page.keyboard.type("Éva");
  await nav(page).getByRole("link", { name: "Settings" }).click();
  await expect(close(page)).toBeFocused();
  // It ends while the question is open, and somebody signs in again in another tab.
  state = "ended";
  await look();
  await expect(nav(page)).toHaveCount(0);
  await expect(question(page)).toHaveCount(0);
  state = "open";
  await look();
  await expect(nav(page)).toBeVisible();
  await expect(question(page)).toHaveCount(0);

  await page.goto("/people/invite");
  await field(page, "Given name").click();
  await page.keyboard.type("Éva");
  const signOut = async () => {
    await nav(page).getByRole("button", { name: "Account" }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();
    await expect(close(page)).toBeFocused();
  };
  await signOut();
  state = "ended";
  await look();
  // Behind the question the navigation is hidden anyway, so only this says that the answer has arrived.
  await expect(question(page)).toHaveCount(0);
  await expect(nav(page)).toHaveCount(0);
  state = "open";
  await look();
  await expect(nav(page)).toBeVisible();

  await page.goto("/people/invite");
  await field(page, "Given name").click();
  await page.keyboard.type("Éva");
  await signOut();
  // Whoever signed in now must not be signed out by the question of somebody else.
  state = "other";
  const loaded = page.waitForEvent("load");
  await look();
  await loaded;
  await expect(field(page, "Given name")).toHaveValue("");
  expect(signedOut).toBe(0);

  // The page is loaded again, also if the question was about a step back.
  state = "open";
  await page.goto("/settings");
  await nav(page).getByRole("link", { name: "People" }).click();
  await page.getByRole("link", { name: "Invite somebody" }).click();
  await field(page, "Given name").click();
  await page.keyboard.type("Éva");
  await page.evaluate(() => {
    history.back();
    document.body.dataset["of"] = "the first person";
  });
  await expect(close(page)).toBeFocused();
  // A step in the history could cancel the loading.
  await page.evaluate(() => {
    history.go = () => {
      sessionStorage.setItem("stepped", "yes");
    };
  });
  state = "other";
  await look();
  await expect(page.locator("body")).not.toHaveAttribute("data-of");
  await expect(nav(page)).toBeVisible();
  expect(
    await page.evaluate(() => sessionStorage.getItem("stepped")),
  ).toBeNull();
  expect(asked).toEqual([]);
});

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    test(`the question looks right: ${language}, ${colorScheme}`, async ({
      page,
    }) => {
      await page.emulateMedia({ colorScheme });
      await page.addInitScript((tag) => {
        localStorage.setItem("language", tag);
      }, language);
      await page.goto("/people/invite");
      await page.locator("form input").first().fill("Éva");
      await page.locator("nav a").first().click();
      for (const width of [1440, 1024, 390]) {
        await page.setViewportSize({ width, height: 844 });
        await expect(page.getByRole("dialog")).toBeInViewport({ ratio: 1 });
        await settled(page);
        const { SHOTS } = process.env;
        if (SHOTS)
          await page.screenshot({
            path: `${SHOTS}/unsaved-${language}-${colorScheme}-${String(width)}.png`,
          });
      }
      const { violations } = await new AxeBuilder({ page })
        .include("[role=dialog]")
        .analyze();
      expect(violations).toEqual([]);
    });
  }
}
