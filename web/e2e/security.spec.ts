// The tasks that begin in the settings and run on the pages of the sign-in.
import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import { administer } from "./engine";
import { fillIn, otp, password, person, signIn } from "./people";
import { expect, test } from "./test";
import { totp } from "./totp";

test.use({ storageState: { cookies: [], origins: [] } });
test.beforeEach(({ problems }) => {
  problems.allow(/status of 401/);
});

const button = (page: Page, name: string) => page.getByRole("button", { name });
const status = (page: Page) => page.locator("#security").getByRole("status");
const submit = (page: Page) =>
  page.locator("[type=submit]:visible").first().click();

/** Signs somebody in and opens the settings. */
async function settings(page: Page) {
  const somebody = await person();
  await signIn(page, somebody.username);
  await page.goto("/settings");
  // Before that the page would still take the task that a test remembers.
  await expect(page.locator("#security")).toBeVisible();
  return somebody;
}

async function credentials(id: string) {
  const list = (await administer("GET", `/users/${id}/credentials`)) as {
    type: string;
  }[];
  return list.map(({ type }) => type).sort();
}

test("a person changes the password, and only the new one works", async ({
  page,
}) => {
  const { username } = await settings(page);
  await button(page, "Change password").click();
  const chosen = "another long password";
  await page.locator("#password-new").fill(chosen);
  await page.locator("#password-confirm").fill(chosen);
  await submit(page);
  await expect(page).toHaveURL("/settings#security");
  await expect(status(page)).toHaveText("Your password is changed.");
  // Said once.
  await page.reload();
  await expect(button(page, "Change password")).toBeVisible();
  await expect(status(page)).toHaveText("");

  await page.context().clearCookies();
  await page.goto("/api/v1/sign-in");
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(password);
  await submit(page);
  await expect(page.locator("main .kc-feedback-text").first()).toBeVisible();
  await fillIn(page, username, chosen);
  await page.waitForURL((url) => url.pathname === "/");
});

test("a person adds another authenticator app", async ({ page }) => {
  const { id } = await settings(page);
  await button(page, "Add app").click();
  const shown = await page.locator("#totpSecret").inputValue();
  await page.locator("#totp").fill(totp(shown));
  await page.locator("#userLabel").fill("Tablet");
  await submit(page);
  await expect(status(page)).toHaveText("The authenticator app is added.");
  expect(await credentials(id)).toEqual([otp.type, otp.type, "password"]);
});

test("a person adds a passkey, with the keyboard", async ({ page }) => {
  const session = await page.context().newCDPSession(page);
  await session.send("WebAuthn.enable");
  await session.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
    },
  });
  // The device would answer the sign-in page at once, so the person signs in before it knows a passkey.
  const { id } = await settings(page);
  await button(page, "Add passkey").press("Enter");
  page.once("dialog", (dialog) => void dialog.accept("Laptop"));
  // The button works only when the scripts of the page have run.
  await page.waitForLoadState();
  await page.locator("#registerWebAuthn").press("Enter");
  await expect(status(page)).toContainText("The passkey is added.");
  expect(await credentials(id)).toEqual([
    "otp",
    "password",
    "webauthn-passwordless",
  ]);
});

test("the place of the message is empty at first, so that a screen reader notices it", async ({
  page,
}) => {
  await settings(page);
  await page.addInitScript(() => {
    sessionStorage.setItem("task", "password");
    const look = () => {
      const place = document.querySelector("#security [role=status]");
      if (place) document.body.dataset["first"] = `[${place.textContent}]`;
      else requestAnimationFrame(look);
    };
    requestAnimationFrame(look);
  });
  await page.goto("/settings?task=password&outcome=done#security");
  await expect(status(page)).toHaveText("Your password is changed.");
  await expect(page.locator("body")).toHaveAttribute("data-first", "[]");
});

test("a link from elsewhere cannot claim a result", async ({ page }) => {
  await settings(page);
  for (const outcome of ["done", "failed", "unknown"]) {
    await page.goto(`/settings?task=password&outcome=${outcome}#security`);
    await expect(page).toHaveURL("/settings#security");
    // Longer than the message waits.
    await page.waitForTimeout(300);
    await expect(status(page)).toHaveText("");
  }
});

test("a cancelled task changes nothing and says nothing", async ({ page }) => {
  const { id } = await settings(page);
  for (const name of ["Change password", "Add app", "Add passkey"]) {
    await button(page, name).click();
    await page.getByRole("button", { name: "Cancel" }).click();
    await expect(page).toHaveURL("/settings#security");
    await expect(button(page, name)).toBeVisible();
    await expect(status(page)).toHaveText("");
  }
  expect(await credentials(id)).toEqual(["otp", "password"]);
});

for (const locale of ["en", "hu"] as const)
  test.describe(locale, () => {
    test.use({ locale });
    test("the section is complete in every size and theme", async ({
      page,
    }) => {
      await settings(page);
      for (const outcome of ["done", "failed", "unknown"])
        for (const colorScheme of ["dark", "light"] as const) {
          await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
          await page.evaluate(() => {
            sessionStorage.setItem("task", "passkey");
          });
          await page.goto(`/settings?task=passkey&outcome=${outcome}#security`);
          await expect(status(page)).not.toHaveText("");
          for (const width of [1440, 1024, 390]) {
            await page.setViewportSize({ width, height: 900 });
            expect(
              await page.evaluate(() => document.documentElement.scrollWidth),
            ).toBeLessThanOrEqual(width);
            if (process.env["SHOTS"])
              await page.screenshot({
                path: `${process.env["SHOTS"]}/security-${outcome}-${locale}-${colorScheme}-${String(width)}.png`,
              });
          }
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations.map(({ id }) => id)).toEqual([]);
        }
      expect(await page.locator("body").innerText()).not.toMatch(/keycloak/i);
    });
  });
