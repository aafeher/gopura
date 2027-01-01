// The whole path of an application: added in the portal, connected with what its page shows, and used by people who have
// no role, get one by a request, and lose it again. The application is examples/app.
import { type ChildProcess, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";
import { writeFile } from "node:fs/promises";

import type { Browser, Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administer } from "./engine";
import { administratorSession, fillIn, person } from "./people";
import { expect, test } from "./test";

// The five ports before it belong to scripts/serve-for-e2e.sh.
const address = `http://localhost:${String(Number(process.env["E2E_PORT"] ?? "28481") + 5)}`;

const portal = `http://localhost:${process.env["E2E_PORT"] ?? "28481"}`;

type Schemas = components["schemas"];

/** How long the application believes the roles that it has seen. */
const session = 8_000;

test.use({ storageState: administratorSession });

let application: ChildProcess | undefined;
test.afterEach(async () => {
  if (application?.exitCode !== null) return;
  application.kill();
  await once(application, "exit");
});

const field = (page: Page, name: string) =>
  page.getByLabel(name, { exact: true });

/** Adds an application with the role in the form, and returns what its page shows. */
async function add(page: Page, key: string, url: string, role: string) {
  await page.goto("/applications");
  await page.getByRole("link", { name: "Add an application" }).click();
  await expect(
    page.getByRole("heading", { level: 2, name: "Add an application" }),
  ).toBeFocused();
  await field(page, "Key").first().fill(key);
  await field(page, "Name (English)").first().fill(key);
  await field(page, "Address").fill(`${url}/`);
  await field(page, "Redirect addresses").fill(`${url}/callback`);
  const group = page.getByRole("group", { name: "Role 1" });
  await group.getByLabel("Key", { exact: true }).fill(role);
  await group.getByLabel("Name (English)").fill(role);
  await page
    .getByRole("button", { name: "Add the application", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { level: 2, name: key }),
  ).toBeFocused();
  await expect(
    page.locator("section").getByText("Being set up", { exact: true }),
  ).toHaveCount(0, { timeout: 15_000 });
  // Copied as a person would.
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  const shown = async (label: string) => {
    await page.getByRole("button", { name: `Copy: ${label}` }).click();
    await expect(
      page.locator("dl > div").filter({ hasText: label }).first(),
    ).toContainText("Copied");
    return page.evaluate(() => navigator.clipboard.readText());
  };
  await page.getByRole("button", { name: "Show", exact: true }).click();
  return {
    issuer: await shown("Issuer"),
    clientId: await shown("Client ID"),
    secret: await shown("Client secret"),
  };
}

/** Puts somebody into the group of a role, or takes them out, around the portal. */
async function change(method: "PUT" | "DELETE", user: string, role: string) {
  const groups = (await administer(
    "GET",
    `/groups?exact=true&search=${encodeURIComponent(role)}`,
  )) as { id: string }[];
  expect(groups).toHaveLength(1);
  await administer(method, `/users/${user}/groups/${groups[0]?.id ?? ""}`);
}

/** Asks in the portal for the role with this name, lets the administrator approve it, and waits until it counts. */
async function request(
  { request: asks }: Page,
  { request: decides }: Page,
  application: string,
) {
  // Whoever is signed in at the engine is signed in here without a password.
  await asks.get("/api/v1/sign-in");
  const catalog = (await (
    await asks.get("/api/v1/requestable-roles")
  ).json()) as Schemas["Catalog"];
  const headers = { Origin: new URL(portal).origin };
  const asked = await asks.post("/api/v1/access-requests", {
    headers,
    data: {
      roleId: catalog.applications.find(({ key }) => key === application)
        ?.roles[0]?.id,
      reason: "To look things up",
      lastDay: catalog.today,
    },
  });
  expect(asked.status()).toBe(201);
  const { id } = (await asked.json()) as Schemas["AccessRequest"];
  const decided = await decides.post(`/api/v1/access-requests/${id}/decision`, {
    headers,
    data: { step: 1, result: "approve" },
  });
  expect(decided.ok()).toBe(true);
  await expect
    .poll(async () => (await asks.get("/api/v1/assignments")).text())
    .toContain('"status":"active"');
}

/** Opens the application in a browser where nobody is signed in. */
async function visitor(browser: Browser, username: string) {
  const page = await (
    await browser.newContext({ storageState: { cookies: [], origins: [] } })
  ).newPage();
  const problems: string[] = [];
  page.on("console", (message) => problems.push(message.text()));
  await page.goto(address);
  await fillIn(page, username);
  return { page, problems };
}

test("an application lets in only who has a role there, and notices when it is gone", async ({
  page,
  browser,
}, testInfo) => {
  test.slow();
  const id = randomUUID().slice(0, 8);
  const shop = `shop-${id}`;
  const wiki = `wiki-${id}`;
  await add(page, shop, "https://shop.test", "boss");
  const { issuer, clientId, secret } = await add(page, wiki, address, "viewer");
  const file = testInfo.outputPath("client");
  await writeFile(file, secret, { mode: 0o600 });
  const program = spawn("../bin/example-app", {
    env: {
      APP_ISSUER: issuer,
      APP_CLIENT_ID: clientId,
      APP_CLIENT_SECRET_FILE: file,
      APP_URL: address,
      APP_LISTEN: new URL(address).host.replace("localhost", "127.0.0.1"),
      APP_SESSION: `${String(session)}ms`,
    },
    stdio: ["ignore", "ignore", "pipe"],
  });
  application = program;
  let log = "";
  program.stderr.on("data", (part: Buffer) => (log += part.toString()));
  await expect.poll(() => log).toContain("is ready");

  // A role in another application is none here.
  const bela = await person();
  await change("PUT", bela.id, `${shop}:boss`);
  const { page: visit, problems } = await visitor(browser, bela.username);
  const refused = visit.getByRole("heading", { name: "You have no access" });
  const welcome = visit.getByRole("heading", { name: "Your roles here" });
  await expect(refused).toBeVisible();
  await visit.goto(address);
  await expect(refused).toBeVisible();

  // The engine still knows the person, so no password is needed.
  await request(visit, page, wiki);
  await visit.getByRole("link", { name: "Try again" }).click();
  await expect(welcome).toBeVisible();
  await expect(visit.getByRole("listitem")).toHaveText(["viewer"]);
  await expect(visit.getByText("Béla Kiss")).toBeVisible();

  // An open session survives the end of the access, but not for longer than the application believes the roles.
  await visit.goto(address);
  await expect(welcome).toBeVisible();
  await change("DELETE", bela.id, `${wiki}:viewer`);
  const removed = Date.now();
  let survived = 0;
  await expect
    .poll(
      async () => {
        const asked = Date.now();
        await visit.goto(address);
        if (await welcome.isVisible()) survived = asked - removed;
        return refused.isVisible();
      },
      { intervals: [200], timeout: 2 * session },
    )
    .toBe(true);
  testInfo.annotations.push({
    type: "survived",
    description: `${String(survived)} ms of ${String(session)}`,
  });
  expect(survived).toBeLessThan(session);

  // Signing out ends both sessions.
  await change("PUT", bela.id, `${wiki}:viewer`);
  await visit.getByRole("link", { name: "Try again" }).click();
  await expect(welcome).toBeVisible();
  await visit.getByRole("button", { name: "Sign out" }).click();
  await visit.waitForLoadState();
  await visit.locator("[type=submit]:visible").click();
  await expect(visit.locator("[type=submit]")).toHaveCount(0);
  await visit.goto(address);
  await expect(visit.locator("#password")).toBeVisible();

  // The refusals are the only thing that the browser may report.
  expect(problems.filter((problem) => !problem.includes("403"))).toEqual([]);
  expect(log).not.toContain(secret);
  expect(log).not.toContain("eyJ");
});
