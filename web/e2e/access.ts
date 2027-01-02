// Access to an application, for the tests that sign people in there.
import type { Browser, Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administer } from "./engine";
import { fillIn } from "./people";
import { expect } from "./test";

const portal = `http://localhost:${process.env["E2E_PORT"] ?? "28481"}`;

type Schemas = components["schemas"];

/** Puts somebody into the group of a role, or takes them out, around the portal. */
export async function change(
  method: "PUT" | "DELETE",
  user: string,
  role: string,
) {
  const groups = (await administer(
    "GET",
    `/groups?exact=true&search=${encodeURIComponent(role)}`,
  )) as { id: string }[];
  expect(groups).toHaveLength(1);
  await administer(method, `/users/${user}/groups/${groups[0]?.id ?? ""}`);
}

/** Asks in the portal for the role with this name, lets the administrator approve it, and waits until it counts. */
export async function request(
  { request: asks }: Page,
  { request: decides }: Page,
  application: string,
) {
  // Whoever is signed in at the engine is signed in here without a password.
  await asks.get("/api/v1/sign-in");
  const catalog = (await (
    await asks.get("/api/v1/requestable-roles")
  ).json()) as Schemas["Catalog"];
  const headers = { Origin: portal };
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

/** Signs somebody in at the application with this address, in a browser where nobody is signed in. */
export async function visitor(
  browser: Browser,
  address: string,
  username: string,
) {
  const page = await (
    await browser.newContext({ storageState: { cookies: [], origins: [] } })
  ).newPage();
  const problems: string[] = [];
  page.on("console", (message) => problems.push(message.text()));
  await page.goto(address);
  await fillIn(page, username);
  return { page, problems };
}
