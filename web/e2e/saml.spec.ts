// The whole path of an application that uses SAML: added in the portal, connected with what its page shows, and used by
// people who have no role, get one by a request, and lose it again. The application is scripts/saml-app.
import { type ChildProcess, spawn } from "node:child_process";
import { randomUUID } from "node:crypto";
import { once } from "node:events";

import type { Page } from "@playwright/test";

import { change, request, visitor } from "./access";
import { administratorSession, person } from "./people";
import { expect, test } from "./test";

// The seven ports before it belong to scripts/serve-for-e2e.sh and to the example application.
const address = `http://localhost:${String(Number(process.env["E2E_PORT"] ?? "28481") + 7)}`;
const answers = `${address}/saml/answer`;

test.use({ storageState: administratorSession });

let application: ChildProcess | undefined;
const stop = async () => {
  if (application?.exitCode !== null) return;
  application.kill();
  await once(application, "exit");
};
test.afterEach(stop);

/** Starts the application with these settings, and returns what it has logged. */
async function start(settings: Record<string, string>) {
  await stop();
  const program = spawn("../bin/saml-app", {
    env: { APP_ANSWERS: answers, ...settings },
    stdio: ["ignore", "ignore", "pipe"],
  });
  application = program;
  let log = "";
  program.stderr.on("data", (part: Buffer) => (log += part.toString()));
  await expect.poll(() => log).toContain("is ready");
  return () => log;
}

const field = (page: Page, name: string) =>
  page.getByLabel(name, { exact: true });

/** Adds an application with one role in the form, and returns what its page shows. */
async function add(page: Page, key: string, entityId: string, url: string) {
  await page.goto("/applications/add");
  await page.getByRole("radio", { name: /with SAML$/ }).click();
  await field(page, "Key").first().fill(key);
  await field(page, "Name (English)").first().fill(key);
  await field(page, "Address").fill(new URL("/", url).href);
  await field(page, "Entity ID").fill(entityId);
  await field(page, "Addresses for the answer (ACS)").fill(url);
  const group = page.getByRole("group", { name: "Role 1" });
  await group.getByLabel("Key", { exact: true }).fill("viewer");
  await group.getByLabel("Name (English)").fill("viewer");
  await page
    .getByRole("button", { name: "Add the application", exact: true })
    .click();
  await expect(
    page.getByRole("heading", { level: 2, name: key }),
  ).toBeFocused();
  await expect(
    page.locator("section").getByText("Being set up", { exact: true }),
  ).toHaveCount(0, { timeout: 15_000 });
  await page.context().grantPermissions(["clipboard-read", "clipboard-write"]);
  const shown = async (label: string) => {
    await page
      .getByRole("button", { name: `Copy: ${label}`, exact: true })
      .click();
    await expect(
      page.locator("dl > div").filter({ hasText: label }).first(),
    ).toContainText("Copied");
    return page.evaluate(() => navigator.clipboard.readText());
  };
  return {
    metadata: await shown("Metadata address"),
    issuer: await shown("Entity ID of the sign-in service"),
    signIn: await shown("Sign-in address (SSO)"),
    certificate: await shown("Certificate"),
  };
}

test("an application with SAML lets in only who has a role there", async ({
  page,
  browser,
}) => {
  test.slow();
  const id = randomUUID().slice(0, 8);
  const plans = `plans-${id}`;
  const other = `other-${id}`;
  const entityId = `https://${plans}.test/metadata`;
  await add(page, other, `${other}-by-name`, "https://other.test/saml");
  const { metadata, issuer, signIn, certificate } = await add(
    page,
    plans,
    entityId,
    answers,
  );
  let log = await start({ APP_ENTITY_ID: entityId, APP_METADATA: metadata });

  // A role in another application is none here, also if it has the same name.
  const bela = await person();
  await change("PUT", bela.id, `${other}:viewer`);
  const { page: visit, problems } = await visitor(
    browser,
    address,
    bela.username,
  );
  const refused = visit.getByRole("heading", { name: "You have no access" });
  const welcome = visit.getByRole("heading", {
    name: `Your roles here, ${bela.username}`,
  });
  await expect(refused).toBeVisible();

  // The engine still knows the person, so no password is needed.
  await request(visit, page, plans);
  await visit.goto(address);
  await expect(welcome).toBeVisible();
  await expect(visit.getByRole("listitem")).toHaveText(["viewer"]);

  await change("DELETE", bela.id, `${plans}:viewer`);
  await visit.goto(address);
  await expect(refused).toBeVisible();
  expect(log()).not.toContain("wrong");

  // An application that reads no metadata gets each value by hand.
  await change("PUT", bela.id, `${plans}:viewer`);
  log = await start({
    APP_ENTITY_ID: entityId,
    APP_ISSUER: issuer,
    APP_SIGN_IN: signIn,
    APP_CERTIFICATE: certificate,
  });
  await visit.goto(address);
  await expect(welcome).toBeVisible();
  expect(log()).not.toContain("wrong");

  // The refusals are the only thing that the browser may report.
  expect(problems.filter((problem) => !problem.includes("403"))).toEqual([]);
});
