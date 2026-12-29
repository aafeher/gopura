import { randomUUID } from "node:crypto";

import type { Page } from "@playwright/test";

import { administer } from "./engine";
import { totp } from "./totp";

/** The session that the tests share. */
export const signedIn = "test-results/signed-in.json";

/** The one of the first administrator. */
export const administratorSession = "test-results/administrator.json";

export const password = "correct horse battery staple";

const secret = "secret-of-e2e-secret";

/** The authenticator app of the people in the tests. */
export const otp = {
  type: "otp",
  userLabel: "Phone",
  secretData: JSON.stringify({ value: secret }),
  credentialData: JSON.stringify({
    subType: "totp",
    digits: 6,
    period: 30,
    counter: 0,
    algorithm: "HmacSHA1",
  }),
};

export async function person() {
  const username = `bela-${randomUUID().slice(0, 8)}`;
  const id = (await administer("POST", "/users", {
    username,
    email: `${username}@example.org`,
    firstName: "Béla",
    lastName: "Kiss",
    enabled: true,
    credentials: [{ type: "password", value: password }, otp],
  })) as string;
  return { id, username };
}

/** Fills in the page that asks for the code. */
export async function fillInCode(page: Page) {
  await page.locator("#otp").fill(totp(secret));
  await page.locator("[type=submit]:visible").first().click();
}

/** Fills in the sign-in pages. */
export async function fillIn(
  page: Page,
  username: string,
  secretWord = password,
) {
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(secretWord);
  await page.locator("[type=submit]:visible").first().click();
  await fillInCode(page);
}

export async function signIn(page: Page, username: string) {
  await page.goto("/api/v1/sign-in");
  await fillIn(page, username);
  await page.waitForURL((url) => url.pathname === "/");
}
