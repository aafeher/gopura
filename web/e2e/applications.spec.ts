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

/** What a role has as long as nobody says something else. */
const usual = {
  requestable: true,
  critical: false,
  approvers: [{ kind: "manager" }],
};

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
        { key: "viewer", name: { en: "Reader" }, ...usual },
        { key: "editor", name: { en: "Writer" }, ...usual },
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
  for (const path of [
    "/applications",
    "/applications/add",
    `/applications/${randomUUID()}`,
    `/applications/${randomUUID()}/edit`,
    `/applications/${randomUUID()}/exclusions/add`,
    `/applications/${randomUUID()}/roles/add`,
    `/applications/${randomUUID()}/roles/${randomUUID()}`,
  ]) {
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
  await expect(
    page.locator("section").getByText("Being set up", { exact: true }),
  ).toHaveCount(0, { timeout: 15_000 });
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
    connection: "oidc",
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
    reviewMonths: 6,
    nextReview: "2027-09-01",
    openReview: { id: id(90), lastDay: "2027-03-22" },
    issuer: "https://access.example.org/realms/gopura",
    roles: [
      {
        id: id(2),
        key: "viewer",
        name: texts("Reader", "Olvasó"),
        description: texts("Reads every page.", "Minden oldalt olvashat."),
        requestable: true,
        critical: false,
        maxDays: 365,
        approvers: [{ kind: "application_owner" }],
      },
      {
        id: id(3),
        key: "Regional_Administrator-of-the-whole-wiki",
        name: texts("Administrator", "Adminisztrátor"),
        description: {},
        requestable: false,
        critical: true,
        maxDays: 30,
        approvers: [
          { kind: "manager" },
          {
            kind: "person",
            person: {
              id: id(9),
              displayName: "Maximiliana Featherstonehaugh-Cholmondeley",
              username: "m.featherstonehaugh",
            },
          },
        ],
      },
    ],
    exclusions: [
      {
        id: id(6),
        role: { id: id(2), name: texts("Reader", "Olvasó") },
        other: {
          id: id(3),
          name: texts("Administrator", "Adminisztrátor"),
          application: { id: id(1), name: texts("Wiki") },
        },
        reason: "Whoever changes pages needs no role to read them.",
        holders: [],
        holderCount: 0,
      },
      {
        id: id(7),
        role: { id: id(3), name: texts("Administrator", "Adminisztrátor") },
        other: {
          id: id(8),
          name: texts("Approver of payments in all regional offices"),
          application: { id: id(4), name: texts("Payroll") },
        },
        reason: "Nobody checks their own work.\nAsked for by the auditors.",
        holders: [
          {
            id: id(9),
            displayName: "Maximiliana Featherstonehaugh-Cholmondeley",
            username: "m.featherstonehaugh",
          },
        ],
        holderCount: 12,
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
    exclusions: [],
    status: "retired",
  },
);

/** It signs people in with SAML. */
const archive: Details = {
  ...wiki,
  id: id(10),
  key: "archive",
  connection: "saml",
  entityId:
    "https://archive.regional.flood-control.example.org/plugins/saml/metadata",
  name: texts("Archive of all plans", "Tervtár"),
  exclusions: [],
  redirectUris: [
    "https://archive.regional.flood-control.example.org/plugins/saml/acs",
  ],
};

async function pretend(page: Page, list = applications) {
  await page.route("**/api/v1/applications", (route) =>
    route.fulfill({ json: { applications: list } }),
  );
  await page.route("**/api/v1/applications/*", (route) =>
    route.fulfill({
      json: list.find((one) => route.request().url().endsWith(one.id)),
    }),
  );
  await page.route("**/api/v1/saml-certificate", (route) =>
    route.fulfill({
      json: {
        certificate: "-----BEGIN CERTIFICATE-----",
        validUntil: "2037-01-02T10:00:00Z",
      },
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

const field = (page: Page, label: string) =>
  page.getByRole("textbox", { name: label, exact: true });
const roleGroup = (page: Page, number: number) =>
  page.getByRole("group", { name: `Role ${String(number)}`, exact: true });

test("an application is added with its roles, and the engine has it", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 409/);
  const key = `shop-${randomUUID().slice(0, 8)}`;
  await page.goto("/applications");
  await page.getByRole("link", { name: "Add an application" }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Add an application" }),
  ).toBeFocused();
  await field(page, "Key").first().fill(` ${key.toUpperCase()} `);
  await field(page, "Name (English)").first().fill("Shop\t for all ");
  await field(page, "Address").fill("https://shop.test/");
  await field(page, "Redirect addresses").fill(
    "https://shop.test/callback\n\n https://shop.test/other \nhttps://shop.test/callback",
  );
  // The new language is there for every text, and the focus is where somebody goes on.
  await button(page, "Add another language").click();
  await page.getByRole("menuitem", { name: "Magyar" }).click();
  await expect(field(page, "Name (Hungarian)").first()).toBeFocused();
  await page.keyboard.type("Bolt");
  await expect(button(page, "Add another language")).toHaveCount(0);

  const first = roleGroup(page, 1);
  await first.getByLabel("Key", { exact: true }).fill("Viewer");
  await first.getByLabel("Name (English)").fill("Reader");
  await first.getByLabel("Name (Hungarian)").fill("Olvasó");
  await button(page, "Another role").click();
  await expect(
    roleGroup(page, 2).getByLabel("Key", { exact: true }),
  ).toBeFocused();
  await page.keyboard.type("unwanted");
  await button(page, "Another role").click();
  await roleGroup(page, 3).getByLabel("Key", { exact: true }).fill("editor");
  await roleGroup(page, 3).getByLabel("Name (English)").fill("Writer");
  await button(page, "Remove role 2").click();
  await expect(button(page, "Another role")).toBeFocused();
  await expect(
    roleGroup(page, 2).getByLabel("Key", { exact: true }),
  ).toHaveValue("editor");

  const sent = page.waitForRequest(
    (request) =>
      request.method() === "POST" && request.url().endsWith("/applications"),
  );
  await field(page, "Address").press("Control+Enter");
  expect((await sent).postDataJSON()).toEqual({
    key,
    connection: "oidc",
    name: { en: "Shop  for all", hu: "Bolt" },
    description: {},
    url: "https://shop.test/",
    redirectUris: ["https://shop.test/callback", "https://shop.test/other"],
    pkce: true,
    signatureAlgorithm: "ES256",
    reviewMonths: 12,
    roles: [
      {
        key: "Viewer",
        name: { en: "Reader", hu: "Olvasó" },
        description: {},
        ...usual,
      },
      { key: "editor", name: { en: "Writer" }, description: {}, ...usual },
    ],
  });
  await expect(
    page.getByRole("heading", { level: 2, name: "Shop for all" }),
  ).toBeFocused();
  await expect(
    page.locator("section").getByText("Being set up", { exact: true }),
  ).toHaveCount(0, { timeout: 15_000 });
  const id = new URL(page.url()).pathname.split("/").at(-1) ?? "";
  expect(await administer("GET", `/clients/${id}`)).toMatchObject({
    clientId: key,
    redirectUris: expect.arrayContaining([
      "https://shop.test/callback",
      "https://shop.test/other",
    ]),
  });
  await expect(rows(page).filter({ hasText: key })).toBeVisible();

  // The key belongs to this one now.
  await page.getByRole("link", { name: "Add an application" }).click();
  await field(page, "Key").first().fill(key);
  await field(page, "Name (English)").first().fill("Another");
  await field(page, "Address").fill("https://another.test/");
  await field(page, "Redirect addresses").fill("https://another.test/back");
  await roleGroup(page, 1).getByLabel("Key", { exact: true }).fill("user");
  await roleGroup(page, 1).getByLabel("Name (English)").fill("User");
  await button(page, "Add the application").click();
  await expect(field(page, "Key").first()).toBeFocused();
  await expect(field(page, "Key").first()).toHaveAccessibleDescription(
    /already in use/,
  );
});

test("the usual roles are filled in, and nothing that was typed is lost", async ({
  page,
}) => {
  await pretend(page);
  await page.goto("/applications/add");
  const keys = page.locator("[data-key]");
  await button(page, "User, administrator").click();
  await expect(keys).toHaveCount(2);
  await expect(keys.first()).toHaveValue("user");
  await roleGroup(page, 1).getByLabel("Key", { exact: true }).fill("Editor");
  await roleGroup(page, 1).getByLabel("Name (English)").fill("Writer");
  await button(page, "Add another language").click();
  await page.getByRole("menuitem", { name: "Magyar" }).click();
  await expect(field(page, "Name (Hungarian)").first()).toBeFocused();
  await button(page, "Viewer, editor, administrator").click();
  await expect(keys).toHaveCount(3);
  await expect(roleGroup(page, 2)).toContainText("This role is critical");
  await expect(page.getByText("1 role added")).toBeVisible();
  await button(page, "User, administrator").click();
  await expect(keys).toHaveCount(4);
  await button(page, "User, administrator").click();
  await expect(page.getByText("These roles are all there")).toBeVisible();
  await button(page, "Remove role 4").click();

  await field(page, "Key").first().fill("plans");
  await field(page, "Name (English)").first().fill("Plans");
  await field(page, "Address").fill("https://plans.test/");
  await field(page, "Redirect addresses").fill("https://plans.test/in");
  const sent = page.waitForRequest((request) => request.method() === "POST");
  await button(page, "Add the application").click();
  const { roles } = (await sent).postDataJSON() as { roles: unknown[] };
  expect(roles).toEqual([
    {
      key: "Editor",
      name: { en: "Writer" },
      description: { en: "Can use the application for daily work." },
      ...usual,
    },
    {
      key: "admin",
      name: { en: "Administrator" },
      description: { en: "Can change the settings, and what others may do." },
      requestable: true,
      critical: true,
      approvers: [{ kind: "manager" }, { kind: "application_owner" }],
    },
    {
      key: "viewer",
      name: { en: "Viewer", hu: "Megtekintő" },
      description: {
        en: "Can see everything and change nothing.",
        hu: "Mindent láthat, de semmit nem módosíthat.",
      },
      ...usual,
    },
  ]);
});

test("an application is connected with SAML, and its page says what the engine does", async ({
  page,
  context,
  problems,
}) => {
  problems.allow(/status of 409/);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  const key = `plans-${randomUUID().slice(0, 8)}`;
  const entityId = `https://${key}.test/metadata`;
  const fill = async (key: string, entityId: string) => {
    await page.goto("/applications/add");
    await page.getByRole("radio", { name: /with SAML$/ }).click();
    await expect(page.getByText("For old applications")).toHaveCount(0);
    await field(page, "Key").first().fill(key);
    await field(page, "Name (English)").first().fill(key);
    await field(page, "Address").fill("https://plans.test/");
    await field(page, "Addresses for the answer (ACS)").fill(
      "https://plans.test/saml",
    );
    await roleGroup(page, 1).getByLabel("Key", { exact: true }).fill("reader");
    await roleGroup(page, 1).getByLabel("Name (English)").fill("Reader");
    // Without it nothing is sent.
    await button(page, "Add the application").click();
    await expect(field(page, "Entity ID")).toBeFocused();
    await expect(field(page, "Entity ID")).toHaveAccessibleDescription(
      /^Enter the entity ID/,
    );
    await field(page, "Entity ID").fill(` ${entityId} `);
    await button(page, "Add the application").click();
  };
  await fill(key, entityId);
  await expect(
    page.getByRole("heading", { level: 2, name: key }),
  ).toBeFocused();
  await expect(
    page.locator("section").getByText("Being set up", { exact: true }),
  ).toHaveCount(0, { timeout: 15_000 });
  const own = new URL(page.url()).pathname.split("/").at(-1) ?? "";
  expect(await administer("GET", `/clients/${own}`)).toMatchObject({
    clientId: entityId,
    protocol: "saml",
    redirectUris: ["https://plans.test/saml"],
  });
  await expect(page.getByText("Client secret")).toHaveCount(0);

  const shown = async (label: string) => {
    await button(page, `Copy: ${label}`).click();
    await expect(value(page, label).first()).toContainText("Copied");
    return page.evaluate(() => navigator.clipboard.readText());
  };
  const metadata = await (
    await page.request.get(await shown("Metadata address"))
  ).text();
  expect(metadata).toContain(
    `entityID="${await shown("Entity ID of the sign-in service")}"`,
  );
  expect(metadata).toContain(
    `Location="${await shown("Sign-in address (SSO)")}"`,
  );
  const certificate = await shown("Certificate");
  expect(certificate).toMatch(/^-----BEGIN CERTIFICATE-----\n/);
  expect(metadata).toContain(certificate.replaceAll(/-----[^-]+-----|\s/g, ""));

  // Its name belongs to this one now.
  await fill(`${key}-2`, entityId);
  await expect(field(page, "Entity ID")).toBeFocused();
  await expect(field(page, "Entity ID")).toHaveAccessibleDescription(
    /^Another application has this entity ID/,
  );

  // It can change.
  await page.goto(`/applications/${own}/edit`);
  await expect(field(page, "Entity ID")).toHaveValue(entityId);
  await field(page, "Entity ID").fill(`${key}-by-name`);
  await button(page, "Save").click();
  await expect(
    value(page, "Entity ID").getByText(`${key}-by-name`),
  ).toBeVisible();
  await expect
    .poll(() => administer("GET", `/clients/${own}`))
    .toMatchObject({ clientId: `${key}-by-name` });
});

test("the form says at once what is missing, and then what is wrong", async ({
  page,
  problems,
}) => {
  problems.allow(/status of (409|422)/);
  await page.goto("/applications/add");
  let asked = 0;
  page.on("request", (request) => {
    if (request.method() === "POST") asked++;
  });
  const send = button(page, "Add the application");
  await send.click();
  const wrong = page.locator("[aria-invalid=true]");
  // Key, name, address, redirect addresses, key and name of the role.
  await expect(wrong).toHaveCount(6);
  await expect(field(page, "Key").first()).toBeFocused();
  expect(asked).toBe(0);

  // A description in another language only would never appear for the others.
  await button(page, "Add another language").click();
  await page.getByRole("menuitem", { name: "Magyar" }).click();
  await field(page, "Description (Hungarian)").first().fill("Leírás");
  await field(page, "Key").first().fill("no good key");
  await field(page, "Name (English)").first().fill("Wrong");
  await field(page, "Address").fill("http://wrong.test");
  await field(page, "Redirect addresses").fill(
    "https://right.test/\nhttps://wrong.test/*",
  );
  const role = roleGroup(page, 1);
  await role.getByLabel("Key", { exact: true }).fill("no good");
  await role.getByLabel("Name (English)").fill("Role");
  await send.click();
  await expect(wrong).toHaveCount(1);
  await expect(field(page, "Description (English)").first()).toBeFocused();
  await field(page, "Description (English)").first().fill("Description");
  await send.click();
  await expect(role.getByLabel("Key", { exact: true })).toHaveAttribute(
    "aria-invalid",
    "true",
  );
  await expect(field(page, "Key").first()).toBeFocused();
  await field(page, "Key").first().fill("wrong");
  await role.getByLabel("Key", { exact: true }).fill("good");
  await send.click();
  await expect(wrong).toHaveCount(2);
  await expect(field(page, "Address")).toBeFocused();
  await expect(field(page, "Redirect addresses")).toHaveAccessibleDescription(
    /one in each line/,
  );
  // Two roles with one key: the second is wrong. Without the first there is nothing wrong any more.
  await field(page, "Address").fill("https://right.test/");
  await field(page, "Redirect addresses").fill("https://right.test/");
  await button(page, "Another role").click();
  await roleGroup(page, 2).getByLabel("Key", { exact: true }).fill("GOOD");
  await roleGroup(page, 2).getByLabel("Name (English)").fill("Same");
  await send.click();
  await expect(
    roleGroup(page, 2).getByLabel("Key", { exact: true }),
  ).toBeFocused();
  await expect(wrong).toHaveCount(1);
  await button(page, "Remove role 1").click();
  await expect(wrong).toHaveCount(0);
  await expect(page).toHaveURL(/\/applications\/add$/);
});

test("an administrator says who decides about a role, and for how long it lasts", async ({
  page,
  baseURL,
}) => {
  const { id } = await added(page, baseURL);
  const role = page.getByRole("listitem").filter({ hasText: "viewer" });
  await expect(role).toContainText("The manager decides about requests");
  await role.getByRole("link").click();
  await expect(page.getByRole("radio", { name: /^The manager/ })).toBeChecked();
  await expect(field(page, "Longest time in days")).toHaveValue("");
  await expect(
    page.getByRole("switch", { name: "People can request this role" }),
  ).toBeChecked();

  // Both mistakes are said at once, and the first one has the focus.
  await page.getByRole("radio", { name: "Always the same person" }).click();
  await field(page, "Longest time in days").fill("a month");
  let asked = 0;
  page.on("request", (request) => {
    if (request.method() === "PUT") asked++;
  });
  await button(page, "Save").click();
  await expect(
    page.getByText("Choose somebody who has not left."),
  ).toBeVisible();
  await expect(page.getByText(/^Enter a whole number/)).toBeVisible();
  const person = page.getByRole("button", { name: /^Decides:/ });
  await expect(person).toBeFocused();
  expect(asked).toBe(0);

  await person.click();
  await page.getByRole("option", { name: "Béla Kiss" }).first().click();
  await field(page, "Longest time in days").fill(" 90 ");
  await page.getByRole("switch", { name: /People can request/ }).click();
  await page.getByRole("switch", { name: "Critical role" }).click();
  await button(page, "Save").click();
  await expect(role).toContainText("Béla Kiss decides about requests");
  await expect(role).toContainText("For at most 90 days");
  await expect(role).toContainText("Cannot be requested");
  await expect(role).toContainText("approval needs a fresh sign-in");
  await expect(
    page.getByRole("listitem").filter({ hasText: "editor" }),
  ).not.toContainText("90");

  // Back to the usual. The person who was chosen is not sent along.
  await role.getByRole("link").click();
  await expect(person).toHaveAccessibleName(/Béla Kiss/);
  await page
    .getByRole("radio", { name: "The owner of the application" })
    .click();
  await field(page, "Longest time in days").fill("");
  const sent = page.waitForRequest((request) => request.method() === "PUT");
  await button(page, "Save").click();
  expect((await sent).postDataJSON()).toEqual({
    name: { en: "Reader" },
    description: {},
    requestable: false,
    critical: true,
    approvers: [{ kind: "application_owner" }],
    version: expect.any(String) as unknown,
  });
  await expect(role).toContainText("The owner of the application decides");
  await expect(role).not.toContainText("days");

  // Several people decide, one after the other.
  await role.getByRole("link").click();
  await expect(page.getByRole("button", { name: /^Remove step/ })).toHaveCount(
    0,
  );
  await button(page, "Another step").click();
  const first = page.getByRole("group", { name: /^Step 1:/ });
  const second = page.getByRole("group", { name: /^Step 2:/ });
  await expect(
    second.getByRole("radio", { name: /^The manager/ }),
  ).toBeFocused();
  await expect(first.getByRole("radio", { name: /^The owner/ })).toBeChecked();
  await button(page, "Another step").click();
  await page
    .getByRole("group", { name: /^Step 3:/ })
    .getByRole("radio", { name: "Always the same person" })
    .click();
  await button(page, "Save").click();
  await expect(person).toBeFocused();
  await person.click();
  await page.getByRole("option", { name: "Béla Kiss" }).first().click();
  // The others keep what they have when one goes.
  await button(page, "Remove step 1").click();
  await expect(button(page, "Another step")).toBeFocused();
  await expect(
    first.getByRole("radio", { name: /^The manager/ }),
  ).toBeChecked();
  await expect(person).toHaveAccessibleName(/Béla Kiss/);
  await button(page, "Save").click();
  await expect(role).toContainText("Step 1: The manager of whoever");
  await expect(role).toContainText("Step 2: Béla Kiss");
  await expect(page).toHaveURL(new RegExp(`/applications/${id}$`));
});

test("two roles exclude each other until an administrator allows them together", async ({
  page,
  baseURL,
}) => {
  const other = await added(page, baseURL);
  const { id, name } = await added(page, baseURL);
  // It stays for a moment after it was closed.
  const menu = page.getByRole("listbox");
  const choose = async (label: string, option: string) => {
    await page.getByRole("button", { name: new RegExp(`^${label}: `) }).click();
    await page.getByPlaceholder("Search", { exact: true }).fill(option);
    await page.getByRole("option", { name: option, exact: true }).click();
    await expect(menu).toHaveCount(0);
  };
  await page.getByRole("link", { name: "Exclude a role" }).click();
  await button(page, "Exclude").click();
  await expect(page.getByText("Choose a role.")).toHaveCount(2);
  await expect(page.getByText("Write why nobody may have both.")).toBeVisible();
  await choose("Role of this application", "Writer");
  // The role itself is not among the others.
  await page.getByRole("button", { name: /^Other role: / }).click();
  await expect(page.getByRole("option")).toHaveText(["Reader"]);
  await page.keyboard.press("Escape");
  await expect(menu).toHaveCount(0);
  await choose("Application of the other role", other.name);
  await choose("Other role", "Writer");
  await field(page, "Why not together?").fill("Nobody checks themselves.");
  await button(page, "Exclude").click();

  const pair = page.getByText(`Writer and ${other.name}: Writer`);
  await expect(pair).toBeVisible();
  await expect(page.getByText("Nobody checks themselves.")).toBeVisible();
  // The other application says the same.
  await page.goto(`/applications/${other.id}`);
  await expect(page.getByText(`Writer and ${name}: Writer`)).toBeVisible();
  await page.goto(`/applications/${id}`);
  await button(page, `Allow Writer and ${other.name}: Writer together`).click();
  await button(page, "Allow").click();
  await expect(pair).toHaveCount(0);
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 2, name })).toBeFocused();
});

test("an application and its roles are changed", async ({
  page,
  baseURL,
  problems,
}) => {
  problems.allow(/status of (409|422)/);
  const { id, name, key } = await added(page, baseURL);
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: `Edit ${name}` }),
  ).toBeFocused();
  await expect(field(page, "Name (English)")).toHaveValue(name);
  await expect(field(page, "Redirect addresses")).toHaveValue(
    "https://wiki.test/callback",
  );
  await expect(field(page, "Key")).toHaveCount(0);
  await field(page, "Name (English)").fill(`${name} 2`);
  await field(page, "Description (English)").fill("Two\nlines");
  // An address without encryption is refused, and then corrected.
  const logout = field(page, "Back-channel logout address (optional)");
  await logout.fill("http://wiki.test/ended");
  await button(page, "Save").click();
  await expect(logout).toBeFocused();
  await expect(logout).toHaveAttribute("aria-invalid", "true");
  await logout.fill("https://wiki.test/ended");
  await page.getByRole("button", { name: "Owner:" }).click();
  await page.getByRole("option", { name: "Béla Kiss" }).first().click();
  await page.getByText("For old applications").click();
  await page.getByRole("switch", { name: /without PKCE/ }).click();
  await page.getByRole("radio", { name: /RS256/ }).click();
  await button(page, "Save").click();
  await expect(
    page.getByRole("heading", { level: 2, name: `${name} 2` }),
  ).toBeFocused();
  await expect
    .poll(() => page.getByText(/^Two/).innerText())
    .toBe("Two\nlines");
  await expect(value(page, "PKCE")).toContainText("Not required");
  await expect(value(page, "Back-channel logout address")).toContainText(
    "https://wiki.test/ended",
  );
  await expect(value(page, "Signature algorithm")).toContainText("RS256");
  await expect(rows(page).filter({ hasText: key })).toContainText(`${name} 2`);

  // What was chosen before stands open.
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("radio", { name: /RS256/ })).toBeChecked();
  await expect(
    page.getByRole("button", { name: /^Owner: Béla Kiss/ }),
  ).toBeVisible();
  await page.keyboard.press("Tab");
  await page.getByRole("link", { name: "Cancel" }).click();

  await page.getByRole("link", { name: "Add a role" }).click();
  await field(page, "Key").fill("viewer");
  await field(page, "Name (English)").fill("Manager");
  await button(page, "Add the role").click();
  await expect(field(page, "Key")).toBeFocused();
  await expect(field(page, "Key")).toHaveAccessibleDescription(
    /already in use/,
  );
  await field(page, "Key").fill("manager");
  await button(page, "Add the role").click();
  await page.getByRole("link", { name: "Edit the role Manager" }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Edit the role Manager" }),
  ).toBeFocused();
  await expect(page.getByText("The key manager stays as it is.")).toBeVisible();
  await field(page, "Name (English)").fill("");
  await button(page, "Save").click();
  await expect(field(page, "Name (English)")).toBeFocused();
  await field(page, "Name (English)").fill("Chief");
  await button(page, "Save").click();
  await expect(
    page.getByRole("link", { name: "Edit the role Chief" }),
  ).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`/applications/${id}$`));
});

test("nobody overwrites what somebody else has changed", async ({
  page,
  baseURL,
  problems,
}) => {
  problems.allow(/status of 409/);
  const { id, name } = await added(page, baseURL);
  const change = async (address: string) => {
    const url = `/api/v1/applications/${id}`;
    const { version } = (await (await page.request.get(url)).json()) as Details;
    const answer = await page.request.put(url, {
      headers: { Origin: baseURL ?? "" },
      data: {
        name: { en: name },
        url: address,
        redirectUris: ["https://wiki.test/callback"],
        version,
      },
    });
    expect(answer.status()).toBe(200);
  };
  const role = page.getByRole("link", { name: "Edit the role Reader" });
  for (const [open, label] of [
    [page.getByRole("link", { name: "Edit", exact: true }), "Address"],
    [role, "Name (English)"],
  ] as const) {
    await open.click();
    const text = label === "Address" ? "https://mine.test/" : "Mine";
    await field(page, label).fill(text);
    await change(`https://${randomUUID()}.test/`);
    const newer = page.waitForResponse(
      (response) =>
        response.request().method() === "GET" &&
        response.url().endsWith(`/api/v1/applications/${id}`),
    );
    await button(page, "Save").click();
    await expect(page.getByRole("alert")).toContainText("Somebody else");
    // Nothing that was typed is lost, and a second attempt does not overwrite either.
    await (await newer).finished();
    await expect(field(page, label)).toHaveValue(text);
    await button(page, "Save").click();
    await expect(page.getByRole("alert")).toContainText("Somebody else");
    await page.reload();
    await expect(field(page, label)).not.toHaveValue(text);
    await page.getByRole("link", { name: "Cancel" }).click();
  }
});

test("the address of a role that does not exist says so", async ({ page }) => {
  await pretend(page);
  await page.goto(`/applications/${wiki.id}/roles/${id(8)}`);
  await expect(page.getByRole("alert")).toContainText("does not exist");
  await expect(button(page, "Save")).toHaveCount(0);
});

test("a language that the interface does not have survives a change", async ({
  page,
}) => {
  await pretend(page, [
    { ...wiki, name: { en: "Wiki", pl: "Wiki po polsku", "zh-yue": "維基" } },
  ]);
  await page.goto(`/applications/${wiki.id}/edit`);
  await expect(field(page, "Name (Polish)")).toHaveValue("Wiki po polsku");
  // The browser has no name for this one.
  await expect(field(page, "Name (zh-yue)")).toHaveValue("維基");
  const sent = page.waitForRequest((request) => request.method() === "PUT");
  await button(page, "Save").click();
  expect((await sent).postDataJSON()).toMatchObject({
    name: { en: "Wiki", pl: "Wiki po polsku", "zh-yue": "維基" },
    ownerId: id(9),
    version: wiki.version,
  });
});

/** Fills in what a new application needs, with two roles. */
async function fillInNew(page: Page) {
  await field(page, "Key").first().fill("new");
  await field(page, "Name (English)").first().fill("New");
  await field(page, "Address").fill("https://new.test/");
  await field(page, "Redirect addresses").fill("https://new.test/");
  await button(page, "Another role").click();
  for (const number of [1, 2]) {
    const role = roleGroup(page, number);
    await role
      .getByLabel("Key", { exact: true })
      .fill(`role-${String(number)}`);
    await role.getByLabel("Name (English)").fill("Role");
  }
}

test("a failure is said while the form is there, and also afterwards", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 503/);
  await pretend(page);
  let slow = later();
  let sent = 0;
  await page.route("**/api/v1/applications", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    sent++;
    await slow.asked;
    return route.fulfill(failure(503, "server.failed"));
  });
  await page.goto("/applications/add");
  await fillInNew(page);
  await button(page, "Add the application").click();
  // The answer belongs to what was sent, so nothing can be removed from it now.
  await expect(button(page, "Remove role 2")).toBeDisabled();
  await field(page, "Address").press("Control+Enter");
  slow.answer();
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "went wrong",
  );
  await expect(roleGroup(page, 2)).toBeVisible();
  expect(sent).toBe(1);

  slow = later();
  await button(page, "Add the application").click();
  await expect.poll(() => sent).toBe(2);
  await page.getByRole("link", { name: "Cancel" }).click();
  await expect(page).toHaveURL(/\/applications$/);
  slow.answer();
  await expect(
    page.getByText("new was not added", { exact: true }),
  ).toBeVisible();
});

test("a form takes over what is newer until somebody types", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 409/);
  let state: Details = { ...wiki, ready: false };
  await pretend(page, [state]);
  await page.route(`**/api/v1/applications/${wiki.id}`, (route) =>
    route.request().method() === "PUT"
      ? route.fulfill(failure(409, "application.changed"))
      : route.fulfill({ json: state }),
  );
  await page.goto(`/applications/${wiki.id}/edit`);
  await expect(field(page, "Address")).toHaveValue(wiki.url);
  const second = "2026-12-30T11:00:00Z";
  state = { ...state, url: "https://second.test/", version: second };
  await expect(field(page, "Address")).toHaveValue("https://second.test/");
  // What is newer was not typed by anybody.
  await page.getByRole("link", { name: "Cancel" }).click();
  await expect(page.locator("form")).toHaveCount(0);
  await page.goBack();
  await expect(field(page, "Address")).toHaveValue("https://second.test/");
  await field(page, "Address").fill("https://typed.test/");
  state = {
    ...state,
    name: { en: "Third" },
    url: "https://third.test/",
    version: "2026-12-30T12:00:00Z",
  };
  await expect(
    page.getByRole("heading", { level: 2, name: "Edit Third" }),
  ).toBeVisible();
  await expect(field(page, "Address")).toHaveValue("https://typed.test/");
  await page.getByRole("link", { name: "Cancel" }).click();
  await button(page, "Back to the form").click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  const sent = page.waitForRequest((request) => request.method() === "PUT");
  await button(page, "Save").click();
  expect((await sent).postDataJSON()).toMatchObject({ version: second });
  await expect(page.locator("form").getByRole("alert")).toContainText(
    "Somebody else",
  );
});

const views = {
  list: "",
  detail: `/${id(1)}`,
  secret: `/${id(1)}`,
  "setting-up": `/${id(4)}`,
  retired: `/${id(5)}`,
  retire: `/${id(1)}`,
  add: "/add",
  templates: "/add",
  mistakes: "/add",
  edit: `/${id(1)}/edit`,
  old: `/${id(4)}/edit`,
  saml: `/${id(10)}`,
  "edit-saml": `/${id(10)}/edit`,
  "add-exclusion": `/${id(1)}/exclusions/add`,
  "add-role": `/${id(1)}/roles/add`,
  "edit-role": `/${id(1)}/roles/${id(2)}`,
};

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    for (const [name, path] of Object.entries(views))
      test(`${name} fits and is accessible: ${language}, ${colorScheme}`, async ({
        page,
      }) => {
        await page.emulateMedia({ colorScheme });
        await page.addInitScript((tag) => {
          localStorage.setItem("language", tag);
        }, language);
        await pretend(page, [...applications, archive]);
        await page.goto(`/applications${path}`);
        await expect(page.locator("[data-title]").last()).toBeVisible();
        await expect(rows(page)).toHaveCount(4);
        if (name === "secret") {
          await page.locator("dd button[class*=ring]").first().click();
          await expect(page.getByText(/^8Hq2/)).toBeVisible();
        }
        if (name === "retire") {
          await page.locator("main section button").last().click();
          await expect(page.getByRole("dialog")).toBeVisible();
        }
        if (name === "templates") {
          await page.locator("form [role=group] button").first().click();
          await expect(page.locator("[data-key]")).toHaveCount(3);
        }
        if (name === "mistakes") {
          await page.locator("form [type=submit]").click();
          await expect(page.locator("[aria-invalid=true]")).toHaveCount(6);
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
      });
  }
}
