// The list of people and the invitation, up to the first sign-in of the person who got it.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Browser, Page } from "@playwright/test";

import { administer } from "./engine";
import { link, message, received } from "./mail";
import {
  administratorSession,
  password,
  person,
  signedIn,
  signIn,
} from "./people";
import { expect, settled, test } from "./test";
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

/** Whether the engine lets somebody in. */
async function enabled(username: string) {
  const [account] = (await administer(
    "GET",
    `/users?exact=true&username=${username}`,
  )) as { enabled: boolean }[];
  return account?.enabled;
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

/** Somebody who has signed in, in a browser of their own. */
async function active(browser: Browser) {
  const { username } = await person();
  const page = await stranger(browser);
  await signIn(page, username);
  const session = (await (
    await page.request.get("/api/v1/session")
  ).json()) as { personId: string };
  return { page, username, id: session.personId };
}

test("somebody gets another name, address and manager", async ({
  page,
  browser,
  problems,
}) => {
  problems.allow(/status of (409|422)/);
  const bela = await active(browser);
  const boss = await active(browser);
  await page.goto(`/people/${bela.id}`);
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(
    "Edit Béla Kiss",
  );
  await expect(page.getByRole("heading", { level: 2 })).toBeFocused();
  await expect(page).toHaveTitle("Edit – Gopura");

  await field(page, "Given name").fill("");
  await field(page, "Email address").fill("nothing");
  await page.keyboard.press("Control+Enter");
  await expect(field(page, "Given name")).toBeFocused();
  await expect(page.locator("[aria-invalid=true]")).toHaveCount(2);
  await field(page, "Given name").fill("Albert");
  await field(page, "Email address").fill("first@example.org");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(field(page, "Email address")).toBeFocused();
  await expect(field(page, "Email address")).toHaveAccessibleDescription(
    /already has this email address/,
  );
  await field(page, "Email address").fill(`new-${bela.username}@example.org`);

  // The manager, with the keyboard alone.
  const manager = page.getByRole("button", { name: "Manager:" });
  await manager.focus();
  await page.keyboard.press("Enter");
  await page.keyboard.type(boss.username);
  await expect(page.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(manager).toBeFocused();
  await expect(manager).toContainText("Béla Kiss");
  // Escape closes the list, and not the form.
  await page.keyboard.press("Enter");
  await expect(page.getByRole("option").first()).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("option")).toHaveCount(0);
  await expect(field(page, "Given name")).toHaveValue("Albert");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(
    page.getByRole("heading", { name: "Albert Kiss" }),
  ).toBeFocused();
  await expect(
    page.getByText(`new-${bela.username}@example.org`),
  ).toBeVisible();
  // It shows up for the person too, and survives the next sign-in.
  await bela.page.reload();
  await bela.page.request.delete("/api/v1/session");
  await signIn(bela.page, bela.username);
  expect(
    await (await bela.page.request.get("/api/v1/session")).json(),
  ).toMatchObject({ displayName: "Albert Kiss" });

  // The other way round would be a circle.
  await page.getByRole("link", { name: "Béla Kiss" }).last().click();
  await expect(page).toHaveURL(`/people/${boss.id}`);
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await manager.click();
  await page.keyboard.type(bela.username);
  await page.getByRole("option").click();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(manager).toBeFocused();
  await expect(manager).toHaveAccessibleDescription(/would make a circle/);
  await manager.click();
  await page.getByRole("option", { name: "Nobody" }).click();
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page).toHaveURL(`/people/${boss.id}`);
});

test("nobody overwrites what somebody else has just changed", async ({
  page,
  browser,
  problems,
}) => {
  problems.allow(/status of 409/);
  const { id } = await active(browser);
  const other = await page.context().newPage();
  for (const one of [page, other]) {
    await one.goto(`/people/${id}/edit`);
    await expect(field(one, "Given name")).toHaveValue("Béla");
  }
  await field(other, "Given name").fill("Barna");
  await other.getByRole("button", { name: "Save" }).click();
  await expect(
    other.getByRole("heading", { name: "Barna Kiss" }),
  ).toBeFocused();
  await field(page, "Given name").fill("Boldizsár");
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByRole("alert")).toContainText(
    "Somebody else has just changed this.",
  );
  await expect(field(page, "Given name")).toHaveValue("Boldizsár");
  await page.keyboard.press("Tab");
  await page.reload();
  await expect(field(page, "Given name")).toHaveValue("Barna");
});

test("a corrected address gets a new invitation, and the earlier link is dead", async ({
  page,
  browser,
}) => {
  const { address } = await invite(page);
  const earlier = link(await message(address));
  await page.getByRole("link", { name: "Edit", exact: true }).click();
  await field(page, "Email address").fill(`right-${address}`);
  await page.getByRole("button", { name: "Save" }).click();
  await expect(page.getByText(/^\s*Sent on /)).toBeVisible();
  await expect(page.getByText(`right-${address}`)).toBeVisible();
  const guest = await stranger(browser);
  await guest.goto(earlier);
  await expect(guest.locator("a[href*=action-token]")).toHaveCount(0);
  await guest.goto(link(await message(`right-${address}`)));
  await expect(guest.locator("a[href*=action-token]")).toBeVisible();
});

test("somebody becomes an administrator, and stops being one", async ({
  page,
  browser,
}) => {
  const bela = await active(browser);
  await page.goto(`/people/${bela.id}`);
  const make = page.getByRole("button", { name: "Make administrator" });
  await make.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toHaveAccessibleName("Make Béla Kiss an administrator?");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(make).toBeFocused();
  await expect(page).toHaveURL(`/people/${bela.id}`);
  await make.click();
  await dialog.getByRole("button", { name: "Make administrator" }).click();
  await expect(dialog).toHaveCount(0);
  const end = page.getByRole("button", { name: "End administrator role" });
  await expect(end).toBeFocused();

  await bela.page.goto("/people");
  await expect(rows(bela.page).first()).toBeVisible();
  // Nobody ends their own role.
  await bela.page.goto(`/people/${bela.id}`);
  await expect(
    bela.page.getByText(/Only another administrator can end your role/),
  ).toBeVisible();
  await expect(
    bela.page.getByRole("button", { name: "End administrator role" }),
  ).toHaveCount(0);

  await end.click();
  await dialog.getByRole("button", { name: "End administrator role" }).click();
  await expect(make).toBeFocused();
  await bela.page.reload();
  await expect(bela.page.getByRole("heading", { level: 1 })).toHaveText(
    "This page is not for you",
  );
});

test("an auditor reads the log and the report, and nothing else", async ({
  page,
  browser,
}) => {
  const bela = await active(browser);
  const navigation = bela.page.getByRole("navigation", {
    name: "Main navigation",
  });
  await bela.page.goto("/log");
  await expect(bela.page.getByRole("heading", { level: 1 })).toHaveText(
    "This page is not for you",
  );
  await page.goto(`/people/${bela.id}`);
  const give = page.getByRole("button", { name: "Make auditor" });
  await give.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toHaveAccessibleName("Make Béla Kiss an auditor?");
  await dialog.getByRole("button", { name: "Make auditor" }).click();
  await expect(dialog).toHaveCount(0);
  const end = page.getByRole("button", { name: "End auditor role" });
  await expect(end).toBeFocused();

  await bela.page.goto("/");
  await expect(
    navigation.getByRole("link", { name: "Applications" }),
  ).toHaveCount(0);
  await navigation.getByRole("link", { name: "Audit log" }).click();
  await expect(bela.page.getByRole("heading", { level: 1 })).toHaveText(
    "Audit log",
  );
  await rows(bela.page).first().click();
  await expect(bela.page.locator("section")).toContainText(
    "in the chain of the log",
  );
  await navigation.getByRole("link", { name: "Access report" }).click();
  await expect(bela.page.getByRole("heading", { level: 1 })).toContainText(
    "Access",
  );
  await expect(bela.page.getByText("Béla Kiss").first()).toBeVisible();
  for (const path of ["/people", "/applications", "/status"]) {
    await bela.page.goto(path);
    await expect(bela.page.getByRole("heading", { level: 1 })).toHaveText(
      "This page is not for you",
    );
  }

  await end.click();
  await dialog.getByRole("button", { name: "End auditor role" }).click();
  await expect(give).toBeFocused();
  await bela.page.goto("/report");
  await expect(bela.page.getByRole("heading", { level: 1 })).toHaveText(
    "This page is not for you",
  );
});

test("whoever is deactivated is out at once, and can come back", async ({
  page,
  browser,
  problems,
}) => {
  problems.allow(/status of 401/);
  const bela = await active(browser);
  await page.goto(`/people/${bela.id}`);
  const end = page.getByRole("button", { name: "Deactivate" });
  await end.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog).toHaveAccessibleName("Deactivate Béla Kiss?");
  await page.keyboard.press("Escape");
  await expect(end).toBeFocused();
  await expect(page.locator("dl").getByText("Active")).toBeVisible();
  await end.click();
  await dialog.getByRole("button", { name: "Deactivate" }).click();
  await expect(dialog).toHaveCount(0);
  const back = page.getByRole("button", { name: "Reactivate" });
  await expect(back).toBeFocused();
  await expect(page.locator("dl").getByText("Deactivated")).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Edit", exact: true }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Make administrator" }),
  ).toHaveCount(0);

  expect((await bela.page.request.get("/api/v1/session")).status()).toBe(401);
  // The engine follows a moment later. Then its own page refuses the password.
  await expect.poll(async () => enabled(bela.username)).toBe(false);
  await bela.page.goto("/");
  await bela.page.locator("#username").fill(bela.username);
  await bela.page.locator("#password").fill(password);
  await bela.page.locator("[type=submit]:visible").first().click();
  await expect(bela.page.locator("#username")).toBeVisible();
  await expect(bela.page.locator("#otp")).toHaveCount(0);

  await back.click();
  await expect(dialog).toHaveAccessibleName("Reactivate Béla Kiss?");
  await dialog.getByRole("button", { name: "Reactivate" }).click();
  await expect(end).toBeFocused();
  await expect.poll(async () => enabled(bela.username)).toBe(true);
  const again = await stranger(browser);
  await signIn(again, bela.username);
  await expect(again.getByRole("heading", { name: "Home" })).toBeVisible();
});

test("somebody has a last day, and stays after all", async ({
  page,
  browser,
}) => {
  const bela = await active(browser);
  await page.goto(`/people/${bela.id}`);
  const day = page.getByLabel("Last day", { exact: true });
  const save = page.getByRole("button", { name: "Save the last day" });
  await save.click();
  await expect(day).toBeFocused();
  await expect(page.getByText("Choose today or a later day.")).toBeVisible();
  await day.fill("2026-01-01");
  await save.click();
  await expect(day).toBeFocused();
  await expect(page.locator("dl").getByText("Active")).toBeVisible();

  const last = `${String(new Date().getFullYear() + 1)}-01-31`;
  await day.fill(last);
  // What was typed is not lost by accident.
  await nav(page).getByRole("link", { name: "Settings" }).click();
  await page.getByRole("dialog").getByRole("button").first().press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await day.press("Enter");
  const title = page.getByRole("heading", { name: "Access", exact: true });
  await expect(title).toBeFocused();
  await expect(page.locator("dl").getByText("Leaving")).toBeVisible();
  await expect(
    page.getByText(/^\s*The last day of this person is/),
  ).toBeVisible();
  await expect(
    rows(page).filter({ hasText: bela.username }).getByText("Leaving"),
  ).toBeVisible();
  expect((await bela.page.request.get("/api/v1/session")).status()).toBe(200);

  // A day that is only half typed is no wish to remove it.
  await day.fill("");
  await save.click();
  await expect(day).toBeFocused();
  await expect(page.getByText("Choose today or a later day.")).toBeVisible();
  await page.reload();
  await expect(day).toHaveValue(last);

  await page.getByRole("button", { name: "Remove the last day" }).click();
  await expect(title).toBeFocused();
  await expect(page.locator("dl").getByText("Active")).toBeVisible();
  await expect(day).toHaveValue("");
});

test("a second click after a lost answer does not do the opposite", async ({
  page,
  browser,
  problems,
}) => {
  problems.allow(/status of 500/);
  const bela = await active(browser);
  await page.goto(`/people/${bela.id}`);
  const wishes: unknown[] = [];
  await page.route("**/api/v1/people/*/active", async (route) => {
    wishes.push(route.request().postDataJSON());
    if (wishes.length > 1) return route.continue();
    await route.fetch();
    return route.fulfill({ status: 500, body: "" });
  });
  await page.getByRole("button", { name: "Deactivate" }).click();
  const confirm = page
    .getByRole("dialog")
    .getByRole("button", { name: "Deactivate" });
  await confirm.click();
  await expect(page.getByRole("dialog").getByRole("alert")).toBeVisible();
  await expect(page.locator("dl").getByText("Deactivated")).toBeVisible();
  await confirm.click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  expect(wishes).toEqual([{ active: false }, { active: false }]);
  await expect(page.getByRole("button", { name: "Reactivate" })).toBeVisible();
});

test("the invitation of somebody who is deactivated is dead", async ({
  page,
  browser,
}) => {
  const { username, address } = await invite(page);
  const earlier = link(await message(address));
  const dialog = page.getByRole("dialog");
  await page.getByRole("button", { name: "Deactivate" }).click();
  await dialog.getByRole("button", { name: "Deactivate" }).click();
  await expect(page.getByText(/^\s*Sent on /)).toHaveCount(0);
  await expect.poll(async () => enabled(username)).toBe(false);
  const guest = await stranger(browser);
  await guest.goto(earlier);
  await expect(guest.locator("a[href*=action-token]")).toHaveCount(0);

  await page.getByRole("button", { name: "Reactivate" }).click();
  await dialog.getByRole("button", { name: "Reactivate" }).click();
  await expect(page.locator("dl").getByText("Invited")).toBeVisible();
  await page.getByRole("button", { name: "Send the invitation again" }).click();
  await expect(page.getByText(/^\s*Sent on /)).toBeVisible();
  await guest.goto(earlier);
  await expect(guest.locator("a[href*=action-token]")).toHaveCount(0);
  await guest.goto(link(await message(address)));
  await expect(guest.locator("a[href*=action-token]")).toBeVisible();
});

test("nobody deactivates themselves", async ({ page }) => {
  await page.goto("/people");
  const { personId } = (await (
    await page.request.get("/api/v1/session")
  ).json()) as { personId: string };
  await page.goto(`/people/${personId}`);
  await expect(
    page.getByText(/Nobody can deactivate themselves/),
  ).toBeVisible();
  await expect(page.getByRole("button", { name: "Deactivate" })).toHaveCount(0);
});

const people = [
  ["Ágnes Kovács-Szentgyörgyi", "agnes", "leaving", true],
  ["Bartholomew Montgomery-Featherstonehaugh", "bartholomew", "invited", false],
  ["Cecil Barna", "cecil", "active", false],
  ["Dóra Nagy", "dora", "invited", false],
  ["Emil Varga", "emil", "invited", false],
  ["Fanni Tóth", "fanni", "left", false],
].map(([displayName, username, status, administrator], index) => ({
  id: `0194d3a0-0000-7000-8000-00000000000${String(index)}`,
  displayName,
  username,
  email: `${String(username)}@example.org`,
  status,
  administrator,
  givenName: String(displayName).split(" ")[0],
  familyName: String(displayName).split(" ")[1],
  today: "2026-12-29",
  version: "2026-12-29T09:30:00Z",
  ...(index === 0 && { lastDay: "2099-01-31" }),
  ...(index === 2 && {
    manager: {
      id: "0194d3a0-0000-7000-8000-000000000001",
      displayName: "Bartholomew Montgomery-Featherstonehaugh",
      username: "bartholomew",
    },
  }),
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
      json: people.find(({ id }) => route.request().url().includes(id)),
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
  await expect(rows(page)).toHaveCount(6);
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
  await expect(nav(page).locator("a:visible, button:visible")).toHaveCount(5);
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

const views = {
  list: "/people",
  invited: `/people/${people[1]?.id ?? ""}`,
  "not-sent": `/people/${people[4]?.id ?? ""}`,
  form: "/people/invite",
  active: `/people/${people[2]?.id ?? ""}`,
  edit: `/people/${people[2]?.id ?? ""}/edit`,
  manager: `/people/${people[2]?.id ?? ""}/edit`,
  role: `/people/${people[2]?.id ?? ""}`,
  deactivate: `/people/${people[2]?.id ?? ""}`,
  leaving: `/people/${people[0]?.id ?? ""}`,
  left: `/people/${people[5]?.id ?? ""}`,
  reactivate: `/people/${people[5]?.id ?? ""}`,
};

for (const language of ["en", "hu"] as const)
  for (const colorScheme of ["dark", "light"] as const)
    for (const [name, path] of Object.entries(views))
      test(`${name} looks right: ${language}, ${colorScheme}`, async ({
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
        await page.goto(path);
        await expect(page.locator("[data-title]").last()).toBeVisible();
        await expect(rows(page)).toHaveCount(3);
        if (name === "form") {
          await page.locator("[type=submit]").click();
          await expect(page.locator("[aria-invalid=true]")).toHaveCount(4);
        }
        if (name === "manager") {
          await page.locator("main form button[aria-haspopup]").click();
          // Whoever is leaving is no manager for somebody new.
          await expect(page.getByRole("option")).toHaveCount(2);
        }
        if (["role", "deactivate", "reactivate"].includes(name)) {
          const buttons = page.locator("main section button");
          await (name === "role" ? buttons.first() : buttons.last()).click();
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
          await shot(
            page,
            `people-${name}-${language}-${colorScheme}-${String(width)}`,
          );
          if (width === 1024 || width === 320) continue;
          const axe = new AxeBuilder({ page });
          // An open list hangs at the end of the document. It belongs to its button and not to a part of the page.
          if (name === "manager") axe.disableRules("region");
          const { violations } = await axe.analyze();
          expect(violations).toEqual([]);
        }
      });
