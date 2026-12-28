// Signs in to the portal and out again, through the proxy and the real sign-in engine.
import { randomUUID } from "node:crypto";

import type { Page } from "@playwright/test";

import { administer } from "./engine";
import { expect, test } from "./test";

const password = "correct horse battery staple";

async function person() {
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

async function signIn(page: Page, username: string) {
  await page.goto("/api/v1/sign-in");
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(password);
  await page.locator("[type=submit]:visible").first().click();
  await page.waitForURL((url) => url.pathname === "/");
}

/** Asks from inside the page, as the interface does. */
const session = (page: Page, method = "GET") =>
  page.evaluate(async (method) => {
    const answer = await fetch("/api/v1/session", { method });
    return { status: answer.status, body: (await answer.json()) as unknown };
  }, method);

test("signs in, keeps the session out of reach of scripts, and signs out everywhere", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 401/);
  const { username } = await person();
  await signIn(page, username);
  expect(await session(page)).toEqual({
    status: 200,
    body: { displayName: "Béla Kiss" },
  });
  expect(await page.evaluate(() => document.cookie)).toBe("");
  const cookie = (await page.context().cookies()).find(
    ({ name }) => name === "__Host-gopura-session",
  );
  expect(cookie).toMatchObject({
    httpOnly: true,
    secure: true,
    sameSite: "Lax",
    path: "/",
    expires: -1,
  });

  expect(await session(page, "DELETE")).toEqual({
    status: 200,
    body: { everywhere: true },
  });
  expect((await session(page)).status).toBe(401);
  // The sign-in engine has forgotten the person too, and asks for the password again.
  await page.goto("/api/v1/sign-in");
  await expect(page.locator("#password")).toBeVisible();
});

test("does not sign in with an answer that another browser asked for", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 401/);
  await page.goto("/api/v1/sign-in/callback?state=x&code=y&iss=z");
  await expect(page).toHaveURL(/\/sign-in-failed\?reason=expired$/);
  expect((await session(page)).status).toBe(401);
});
