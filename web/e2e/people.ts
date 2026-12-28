import { randomUUID } from "node:crypto";

import type { Page } from "@playwright/test";

import { administer } from "./engine";

/** The session that the tests share. */
export const signedIn = "test-results/signed-in.json";

const password = "correct horse battery staple";

export async function person() {
  const username = `bela-${randomUUID().slice(0, 8)}`;
  const id = (await administer("POST", "/users", {
    username,
    email: `${username}@example.org`,
    firstName: "Béla",
    lastName: "Kiss",
    enabled: true,
    credentials: [{ type: "password", value: password }],
  })) as string;
  return { id, username };
}

/** Fills in the sign-in page. */
export async function fillIn(page: Page, username: string) {
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(password);
  await page.locator("[type=submit]:visible").first().click();
}

export async function signIn(page: Page, username: string) {
  await page.goto("/api/v1/sign-in");
  await fillIn(page, username);
  await page.waitForURL((url) => url.pathname === "/");
}
