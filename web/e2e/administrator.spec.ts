// The first sign-in of the administrator whom the settings of the installation name.
import { password } from "./people";
import { expect, test } from "./test";
import { totp } from "./totp";

test.use({ storageState: { cookies: [], origins: [] } });

test("the first administrator sets up an app and replaces the start password", async ({
  page,
}) => {
  // The person has only one first sign-in.
  test.skip(test.info().retry > 0 || test.info().repeatEachIndex > 0);
  await page.goto("/api/v1/sign-in");
  await page.locator("#username").fill("first");
  await page.locator("#password").fill("start-password-of-e2e");
  await page.locator("[type=submit]:visible").first().click();

  const secret = await page.locator("#totpSecret").inputValue();
  await page.locator("#totp").fill(totp(secret));
  await page.locator("[type=submit]:visible").first().click();

  await page.locator("#password-new").fill(password);
  await page.locator("#password-confirm").fill(password);
  await page.locator("[type=submit]:visible").first().click();

  await page.waitForURL((url) => url.pathname === "/");
  const session = await page.request.get("/api/v1/session");
  expect(await session.json()).toMatchObject({ displayName: "Dóra Nagy" });
});
