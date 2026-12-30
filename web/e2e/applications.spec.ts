// The applications: the list, what to set in an application, its secret, and its end.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administer } from "./engine";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Details = components["schemas"]["ApplicationDetails"];

test.use({ storageState: administratorSession });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const rows = (page: Page) => page.locator("main li a[data-entry]");
const button = (page: Page, name: string) =>
  page.getByRole("button", { name, exact: true });
const value = (page: Page, label: string) =>
  page
    .locator("dl > div")
    .filter({ has: page.locator("dt", { hasText: label }) })
    .locator("dd");
const failure = (status: number, code: string) => ({
  status,
  contentType: "application/problem+json",
  body: JSON.stringify({ status, title: "", code }),
});

/** Adds an application through the API, and waits until its page is there. */
async function added(page: Page, baseURL: string | undefined) {
  const key = `wiki-${randomUUID().slice(0, 8)}`;
  const answer = await page.request.post("/api/v1/applications", {
    headers: { Origin: baseURL ?? "" },
    data: {
      key,
      name: { en: key.toUpperCase() },
      url: "https://wiki.test/",
      redirectUris: ["https://wiki.test/callback"],
      roles: [
        { key: "viewer", name: { en: "Reader" } },
        { key: "editor", name: { en: "Writer" } },
      ],
    },
  });
  expect(answer.status()).toBe(201);
  const { id } = (await answer.json()) as Details;
  await page.goto(`/applications/${id}`);
  await expect(
    page.getByRole("heading", { level: 2, name: key.toUpperCase() }),
  ).toBeVisible();
  return { id, key, name: key.toUpperCase() };
}

test("whoever is not an administrator sees nothing of them", async ({
  browser,
}) => {
  const page = await (
    await browser.newContext({ storageState: signedIn })
  ).newPage();
  const asked: string[] = [];
  page.on("request", (request) => asked.push(new URL(request.url()).pathname));
  for (const path of ["/applications", `/applications/${randomUUID()}`]) {
    await page.goto(path);
    await expect(page.getByRole("heading", { level: 1 })).toHaveText(
      "This page is not for you",
    );
  }
  await expect(
    nav(page).getByRole("link", { name: "Applications" }),
  ).toHaveCount(0);
  expect(
    asked.filter((path) => path.startsWith("/api/v1/applications")),
  ).toEqual([]);
});

test("the page says what to set in the application, and the engine agrees", async ({
  page,
  context,
  baseURL,
}) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const { id, key, name } = await added(page, baseURL);
  // It becomes ready by itself.
  await expect(page.getByText("Being set up", { exact: true })).toHaveCount(0, {
    timeout: 15_000,
  });
  await expect(value(page, "Client ID")).toContainText(key);
  await expect(value(page, "Redirect address")).toContainText(
    "https://wiki.test/callback",
  );
  await expect(page.getByText("viewer", { exact: true })).toBeVisible();

  const copied = () => page.evaluate(() => navigator.clipboard.readText());
  await button(page, "Copy: Issuer").click();
  await expect(value(page, "Issuer")).toContainText("Copied");
  const issuer = await copied();
  await button(page, "Copy: Discovery address").click();
  await expect(value(page, "Discovery address")).toContainText("Copied");
  const discovery = (await (await page.request.get(await copied())).json()) as {
    issuer: string;
    scopes_supported: string[];
  };
  expect(discovery.issuer).toBe(issuer);

  // The secret appears only on request, and leaves with the page.
  const secret = async () =>
    (
      (await administer("GET", `/clients/${id}/client-secret`)) as {
        value: string;
      }
    ).value;
  const first = await secret();
  expect(await page.content()).not.toContain(first);
  await button(page, "Show").click();
  await expect(value(page, "Client secret")).toContainText(first);
  await button(page, "Hide").click();
  await expect(page.getByText(first)).toHaveCount(0);

  await button(page, "Make a new secret").click();
  const dialog = page.getByRole("dialog", {
    name: `Make a new secret for ${name}?`,
  });
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  expect(await secret()).toBe(first);
  await button(page, "Make a new secret").click();
  await dialog.getByRole("button", { name: "Make a new secret" }).click();
  await expect(dialog).toBeHidden();
  const second = await secret();
  expect(second).not.toBe(first);
  await expect(value(page, "Client secret")).toContainText(second);
  await expect(page.getByText(/Enter it in the application now/)).toBeVisible();
  await button(page, "Copy: Client secret").click();
  await expect(value(page, "Client secret")).toContainText("Copied");
  expect(await copied()).toBe(second);
  await page.reload();
  await expect(button(page, "Show")).toBeVisible();
  expect(await page.content()).not.toContain(second);
});

test("an application is retired, and comes back", async ({ page, baseURL }) => {
  const { id, name } = await added(page, baseURL);
  const enabled = async () =>
    ((await administer("GET", `/clients/${id}`)) as { enabled: boolean })
      .enabled;
  await button(page, "Retire").click();
  await page
    .getByRole("dialog", { name: `Retire ${name}?` })
    .getByRole("button", { name: "Retire" })
    .click();
  await expect(
    page.locator("section").getByText("Retired", { exact: true }),
  ).toBeVisible();
  await expect(rows(page).filter({ hasText: name })).toContainText("Retired", {
    timeout: 15_000,
  });
  expect(await enabled()).toBe(false);
  await button(page, "Reinstate").click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Reinstate" })
    .click();
  await expect(
    page.locator("section").getByText("Active", { exact: true }),
  ).toBeVisible();
  await expect.poll(enabled).toBe(true);
});

const texts = (en: string, hu?: string) => ({ en, ...(hu && { hu }) });
const id = (at: number) => `00000000-0000-4000-8000-00000000000${String(at)}`;
/** Such as they are in a real installation: long, with one language only, not ready, retired. */
const applications: Details[] = [
  {
    id: id(1),
    key: "wiki",
    name: texts("Wiki", "Árvízvédelmi tudástár"),
    description: texts(
      "What we know about floods and dams.\nAsk the owner before you delete a page.",
      "Amit az árvizekről és a gátakról tudunk.\nMielőtt törölsz egy oldalt, kérdezd meg a felelőst.",
    ),
    url: "https://wiki.example.org/",
    status: "active",
    ready: true,
    owner: {
      id: id(9),
      displayName: "Kovácsné Nagy Zsuzsanna",
      username: "zsuzsa",
    },
    redirectUris: [
      "https://wiki.example.org/sign-in/callback",
      "https://old-name-of-the-wiki.regional.flood-control.example.org/plugins/sign-in/callback?realm=staff",
    ],
    pkce: true,
    signatureAlgorithm: "ES256",
    issuer: "https://access.example.org/realms/gopura",
    roles: [
      {
        id: id(2),
        key: "viewer",
        name: texts("Reader", "Olvasó"),
        description: texts("Reads every page.", "Minden oldalt olvashat."),
      },
      {
        id: id(3),
        key: "Regional_Administrator-of-the-whole-wiki",
        name: texts("Administrator", "Adminisztrátor"),
        description: {},
      },
    ],
    version: "2026-12-30T10:00:00Z",
  },
];
const [wiki] = applications as [Details];
applications.push(
  {
    ...wiki,
    id: id(4),
    key: "payroll",
    name: texts("Payroll and working time records of the regional offices"),
    description: {},
    ready: false,
    pkce: false,
    signatureAlgorithm: "RS256",
  },
  {
    ...wiki,
    id: id(5),
    key: "old-shop",
    name: texts("Shop", "Bolt"),
    description: {},
    owner: undefined,
    status: "retired",
  },
);

async function pretend(page: Page, list = applications) {
  await page.route("**/api/v1/applications", (route) =>
    route.fulfill({ json: { applications: list } }),
  );
  await page.route("**/api/v1/applications/*", (route) =>
    route.fulfill({
      json: list.find((one) => route.request().url().endsWith(one.id)),
    }),
  );
  await page.route("**/client-secret", (route) =>
    route.fulfill({
      json: { clientSecret: "8Hq2".repeat(21) },
    }),
  );
}

test("the list finds a name in every language, and the key", async ({
  page,
}) => {
  await pretend(page);
  await page.goto("/applications");
  await expect(rows(page)).toContainText(["Payroll", "Shop", "Wiki"]);
  await expect(rows(page).nth(0)).toContainText("Being set up");
  await expect(rows(page).nth(1)).toContainText("Retired");
  const search = page.getByRole("searchbox");
  for (const [text, name] of [
    ["ARVIZ", "Wiki"],
    ["old-s", "Shop"],
  ] as const) {
    await search.fill(text);
    await expect(rows(page)).toHaveCount(1);
    await expect(rows(page)).toContainText(name);
  }
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(
    page.getByRole("heading", { level: 2, name: "Shop" }),
  ).toBeFocused();
  await expect(page).toHaveURL(/\/applications\/[^/]+\?search=old-s$/);
  await page.keyboard.press("Escape");
  await expect(rows(page)).toBeFocused();
  await search.fill("nothing");
  await expect(page.getByText(/No application matches/)).toBeVisible();
});

test("without applications the page says so", async ({ page }) => {
  await pretend(page, []);
  await page.goto("/applications");
  await expect(page.getByText("There is no application yet.")).toBeVisible();
});

test("a failure is said, and what it means for the secret", async ({
  page,
  problems,
}) => {
  problems.allow(/status of (409|503)/);
  await pretend(page);
  await page.goto(`/applications/${wiki.id}`);
  await page.route("**/client-secret", (route) =>
    route.fulfill(failure(503, "sign_in.unavailable")),
  );
  await button(page, "Show").click();
  await expect(value(page, "Client secret").getByRole("alert")).toBeVisible();
  await page.unroute("**/client-secret");
  await page.route("**/client-secret", (route) =>
    route.fulfill({ json: { clientSecret: "earlier-one" } }),
  );
  await button(page, "Show").click();
  await expect(page.getByText("earlier-one")).toBeVisible();

  // Refused: nothing has happened.
  let answer = failure(409, "application.not_ready");
  await page.route("**/client-secret/renewal", (route) =>
    route.fulfill(answer),
  );
  await button(page, "Make a new secret").click();
  const dialog = page.getByRole("dialog");
  const again = dialog.getByRole("button", { name: "Make a new secret" });
  await again.click();
  await expect(dialog.getByRole("alert")).toContainText("still being set up");
  // No clear answer: the earlier one must not look as if it still worked.
  answer = failure(503, "sign_in.unavailable");
  await again.click();
  await expect(dialog.getByRole("alert")).toContainText("may no longer work");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByText("earlier-one")).toHaveCount(0);
});

/** Answers when the test wants it. */
function later() {
  let answer = () => {};
  const asked = new Promise<void>((resolve) => (answer = resolve));
  return {
    asked,
    answer: () => {
      answer();
    },
  };
}

test("a late answer does not bring the earlier secret back", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 503/);
  await pretend(page);
  const show = later();
  const renewal = later();
  let renewed = false;
  await page.route("**/client-secret", async (route) => {
    await show.asked;
    await route.fulfill({ json: { clientSecret: "earlier-one" } });
  });
  await page.route("**/client-secret/renewal", async (route) => {
    if (!renewed) {
      renewed = true;
      return route.fulfill({ json: { clientSecret: "newer-one" } });
    }
    await renewal.asked;
    return route.fulfill(failure(503, "sign_in.unavailable"));
  });
  await page.goto(`/applications/${wiki.id}`);
  await button(page, "Show").click();
  const dialog = page.getByRole("dialog");
  const renew = async () => {
    await button(page, "Make a new secret").click();
    await dialog.getByRole("button", { name: "Make a new secret" }).click();
  };
  await renew();
  await expect(page.getByText("newer-one")).toBeVisible();
  const answered = page.waitForResponse("**/client-secret");
  show.answer();
  await answered;
  await expect(button(page, "Hide")).toBeEnabled();
  await expect(page.getByText("newer-one")).toBeVisible();
  await expect(page.getByText("earlier-one")).toHaveCount(0);

  // Whoever closes the dialog too early still learns how it ended.
  await expect(dialog).toBeHidden();
  await renew();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  renewal.answer();
  await expect(value(page, "Client secret").getByRole("alert")).toContainText(
    "may no longer work",
  );
  await expect(page.getByText("newer-one")).toHaveCount(0);
  await expect(page.getByText(/Enter it in the application now/)).toHaveCount(
    0,
  );
});

test("a shown secret does not come along to another application", async ({
  page,
}) => {
  await pretend(page);
  await page.goto(`/applications/${wiki.id}`);
  await button(page, "Show").click();
  await expect(page.getByText(/^8Hq2/)).toBeVisible();
  await rows(page).filter({ hasText: "Shop" }).click();
  await expect(page.getByRole("heading", { level: 2 })).toHaveText("Shop");
  await expect(page.getByText(/^8Hq2/)).toHaveCount(0);
  await rows(page).filter({ hasText: "Wiki" }).click();
  await expect(button(page, "Show")).toBeVisible();
  await expect(page.getByText(/^8Hq2/)).toHaveCount(0);
});

test("a slow answer neither stops the waiting nor undoes a change", async ({
  page,
}) => {
  let state: Details = { ...wiki, ready: false };
  let slow = later();
  await pretend(page, [state]);
  let asked = 0;
  await page.route(`**/api/v1/applications/${wiki.id}`, async (route) => {
    const now = state;
    // The first one is the page itself.
    if (++asked > 1) await slow.asked;
    await route.fulfill({ json: now });
  });
  await page.route("**/active", (route) => {
    state = { ...wiki, status: "retired", version: "2026-12-30T11:00:00Z" };
    return route.fulfill({ json: state });
  });
  await page.goto(`/applications/${wiki.id}`);
  const section = page.locator("main section");
  await expect(
    section.getByText("Being set up", { exact: true }),
  ).toBeVisible();
  await expect.poll(() => asked, { timeout: 10_000 }).toBe(2);
  // Longer than the time between two requests.
  await page.waitForTimeout(3000);
  expect(asked).toBe(2);

  await button(page, "Retire").click();
  await page
    .getByRole("dialog")
    .getByRole("button", { name: "Retire" })
    .click();
  await expect(section.getByText("Retired", { exact: true })).toBeVisible();
  slow.answer();
  slow = later();
  await page.waitForTimeout(500);
  await expect(section.getByText("Retired", { exact: true })).toBeVisible();
  await expect(section.getByText("Being set up", { exact: true })).toHaveCount(
    0,
  );
});

test("the page does not ask for ever, because that would keep the session alive", async ({
  page,
}) => {
  await page.clock.install();
  let asked = 0;
  await pretend(page, [{ ...wiki, ready: false }]);
  await page.route(`**/api/v1/applications/${wiki.id}`, (route) => {
    asked++;
    return route.fallback();
  });
  await page.goto(`/applications/${wiki.id}`);
  await expect(button(page, "Retire")).toBeVisible();
  const wait = async (times: number) => {
    for (let time = 0; time < times; time++) {
      const answered = page
        .waitForResponse(`**/api/v1/applications/${wiki.id}`, { timeout: 250 })
        .catch(() => undefined);
      await page.clock.runFor(2000);
      await answered;
    }
  };
  await wait(5);
  expect(asked).toBeGreaterThan(3);
  await wait(60);
  const last = asked;
  expect(last).toBeLessThanOrEqual(61);
  await wait(5);
  expect(asked).toBe(last);
});

test("a value can be copied by hand if the browser refuses", async ({
  page,
}) => {
  await page.addInitScript(() => {
    navigator.clipboard.writeText = () => Promise.reject(new Error("no"));
  });
  await pretend(page);
  await page.goto(`/applications/${wiki.id}`);
  await button(page, "Copy: Client ID").click();
  await expect(value(page, "Client ID")).toContainText("copy it yourself");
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
      await pretend(page);
      const views = {
        list: "",
        detail: `/${id(1)}`,
        secret: `/${id(1)}`,
        "setting-up": `/${id(4)}`,
        retired: `/${id(5)}`,
        retire: `/${id(1)}`,
      };
      for (const [name, path] of Object.entries(views)) {
        await page.goto(`/applications${path}`);
        await expect(page.locator("[data-title]").last()).toBeVisible();
        await expect(rows(page)).toHaveCount(3);
        if (name === "secret") {
          await page.locator("dd button[class*=ring]").first().click();
          await expect(page.getByText(/^8Hq2/)).toBeVisible();
        }
        if (name === "retire") {
          await page.locator("main section button").last().click();
          await expect(page.getByRole("dialog")).toBeVisible();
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
              path: `${process.env["SHOTS"]}/applications-${name}-${language}-${colorScheme}-${String(width)}.png`,
              fullPage: name !== "retire",
            });
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      }
    });
  }
}
