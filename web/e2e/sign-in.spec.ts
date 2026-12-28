// Walks through every page of the sign-in engine that somebody can reach, through the proxy, as in an installation.
import { execFileSync } from "node:child_process";
import { randomUUID } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import { administer } from "./engine";
import { link, message, received } from "./mail";
import { applications, base } from "./prepare";
import { expect, test } from "./test";

const password = "correct horse battery staple";

/** Creates a person and returns the name to sign in with. */
async function person(more: object = {}) {
  const username = `anna-${randomUUID().slice(0, 8)}`;
  await administer("POST", "/users", {
    username,
    email: `${username}@example.org`,
    firstName: "Anna",
    lastName: "Szabó-Kovács",
    enabled: true,
    credentials: [{ type: "password", value: password }],
    ...more,
  });
  return username;
}

const otp = {
  type: "otp",
  userLabel: "Phone",
  secretData: JSON.stringify({ value: "secret-of-e2e-secret" }),
  credentialData: JSON.stringify({
    subType: "totp",
    digits: 6,
    period: 30,
    counter: 0,
    algorithm: "HmacSHA1",
  }),
};
const withOtp = {
  credentials: [{ type: "password", value: password }, otp],
};

const withTwoOtps = {
  credentials: [...withOtp.credentials, { ...otp, userLabel: "Tablet" }],
};

const addressOf = (username: string) => `${username}@example.org`;

/** Asks for a new password on the page that the sign-in page links to. */
async function forget(page: Page, username: string) {
  await open(page);
  await page.locator("a[href*=reset-credentials]").click();
  await page.locator("#username").fill(username);
  await send(page);
  await expect(page.locator("main .pf-v5-c-alert")).toBeVisible();
}

/** Sends a mail in which the administrator asks for something. */
async function ask(username: string, ...actions: string[]) {
  const [user] = (await administer("GET", `/users?username=${username}`)) as {
    id: string;
  }[];
  await administer(
    "PUT",
    `/users/${user?.id ?? ""}/execute-actions-email`,
    actions,
  );
}

async function open(page: Page, parameters: Record<string, string> = {}) {
  const query = new URLSearchParams({
    client_id: applications.usual,
    redirect_uri: `${base}/`,
    response_type: "code",
    scope: "openid",
    ...parameters,
  });
  await page.goto(`/realms/gopura/protocol/openid-connect/auth?${query}`);
}

const mistake = (page: Page) => page.locator("main .kc-feedback-text").first();

async function send(page: Page) {
  await page.locator("[type=submit]:visible").first().click();
}

async function signIn(
  page: Page,
  username: string,
  parameters: Record<string, string> = {},
) {
  await open(page, parameters);
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(password);
  await send(page);
}

/** Opens the page on which the person has to do something before the sign-in is complete. */
async function task(page: Page, action: string) {
  await signIn(page, await person({ requiredActions: [action] }));
}

/** Gives the browser a device for passkeys that always agrees. */
async function device(page: Page) {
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
}

async function signedOut(page: Page, parameters: Record<string, string> = {}) {
  await page.goto(
    `/realms/gopura/protocol/openid-connect/logout?${new URLSearchParams(parameters)}`,
  );
}

async function passkey(page: Page) {
  await device(page);
  const username = await person({ requiredActions: ["webauthn-register"] });
  page.once("dialog", (dialog) => void dialog.accept("Laptop"));
  await signIn(page, username);
  await page.locator("#registerWebAuthn").click();
  await page.waitForURL("**/?**");
  await page.context().clearCookies();
  await signIn(page, username);
}

/** How to get to a page, named after the template of the engine. */
const pages: Record<string, (page: Page) => Promise<void>> = {
  login: open,
  "login with an error": async (page) => {
    await signIn(page, "nobody");
    await expect(mistake(page)).toBeVisible();
  },
  "login-username": (page) => open(page, { client_id: applications.steps }),
  "login-password": async (page) => {
    await open(page, { client_id: applications.steps });
    await page.locator("#username").fill(await person());
    await send(page);
  },
  "login-otp": async (page) => {
    await signIn(page, await person(withOtp));
  },
  "login-otp with two devices": async (page) => {
    await signIn(page, await person(withTwoOtps));
  },
  "login-otp with an error": async (page) => {
    await signIn(page, await person(withOtp));
    await page.locator("#otp").fill("000000");
    await send(page);
    await expect(mistake(page)).toBeVisible();
  },
  "login-reset-password": async (page) => {
    await open(page);
    await page.locator("a[href*=reset-credentials]").click();
  },
  "login with a mail on its way": async (page) => {
    await forget(page, await person());
  },
  "login-verify-email": (page) => task(page, "VERIFY_EMAIL"),
  "login-verify-email asked again too early": async (page) => {
    await task(page, "VERIFY_EMAIL");
    await page
      .locator("#kc-info a, .pf-v5-c-login__main-footer a")
      .first()
      .click();
  },
  "info before the tasks of a mail": async (page) => {
    const username = await person();
    await ask(username, "UPDATE_PASSWORD", "CONFIGURE_TOTP");
    await page.goto(link(await message(addressOf(username))));
  },
  "error with an old link": async (page) => {
    const username = await person();
    await ask(username, "UPDATE_PASSWORD");
    const address = link(await message(addressOf(username)));
    await page.goto(address.slice(0, -4));
  },
  "login-update-password": (page) => task(page, "UPDATE_PASSWORD"),
  "login-update-password with an error": async (page) => {
    await task(page, "UPDATE_PASSWORD");
    await page.locator("#password-new").fill("short");
    await page.locator("#password-confirm").fill("short");
    await send(page);
    await expect(mistake(page)).toBeVisible();
  },
  "login-update-profile": (page) => task(page, "UPDATE_PROFILE"),
  "login-update-profile with an error": async (page) => {
    await task(page, "UPDATE_PROFILE");
    await page.locator("#firstName").clear();
    await page.locator("#email").fill("wrong");
    await send(page);
    await expect(mistake(page)).toBeVisible();
  },
  "login-config-totp": (page) => task(page, "CONFIGURE_TOTP"),
  "login-config-totp by hand": async (page) => {
    await task(page, "CONFIGURE_TOTP");
    await page.locator("#mode-manual").click();
    await expect(page.locator("#kc-totp-secret-key")).toBeVisible();
  },
  "login-recovery-authn-code-config": (page) =>
    task(page, "CONFIGURE_RECOVERY_AUTHN_CODES"),
  "login-recovery-authn-code-input": async (page) => {
    const username = await person({
      requiredActions: ["CONFIGURE_RECOVERY_AUTHN_CODES"],
    });
    await signIn(page, username);
    await page.locator("#kcRecoveryCodesConfirmationCheck").check();
    await send(page);
    await page.waitForURL("**/?**");
    await page.context().clearCookies();
    await signIn(page, username);
  },
  "webauthn-register": (page) => task(page, "webauthn-register"),
  "webauthn-authenticate": passkey,
  "webauthn-error": async (page) => {
    await passkey(page);
    // The device refuses.
    await page.evaluate(() => {
      navigator.credentials.get = () =>
        Promise.reject(new DOMException("", "NotAllowedError"));
    });
    await page.locator("#authenticateWebAuthnButton").click();
  },
  "select-authenticator": async (page) => {
    const username = await person({
      ...withOtp,
      requiredActions: ["CONFIGURE_RECOVERY_AUTHN_CODES"],
    });
    await signIn(page, username);
    const { totp } = await import("./totp");
    await page.locator("#otp").fill(totp("secret-of-e2e-secret"));
    await send(page);
    await page.locator("#kcRecoveryCodesConfirmationCheck").check();
    await send(page);
    await page.waitForURL("**/?**");
    await page.context().clearCookies();
    await signIn(page, username);
    await page.locator("#try-another-way").click();
  },
  "delete-credential": async (page) => {
    const username = await person(withOtp);
    const [user] = (await administer("GET", `/users?username=${username}`)) as {
      id: string;
    }[];
    const credentials = (await administer(
      "GET",
      `/users/${user?.id ?? ""}/credentials`,
    )) as { id: string; type: string }[];
    const id = credentials.find(({ type }) => type === "otp")?.id ?? "";
    const { totp } = await import("./totp");
    await signIn(page, username, {
      kc_action: `delete_credential:${id}`,
    });
    await page.locator("#otp").fill(totp("secret-of-e2e-secret"));
    await send(page);
  },
  "login-oauth-grant": async (page) => {
    await signIn(page, await person(), {
      client_id: applications.consent,
      scope: "openid profile email",
    });
  },
  "login-page-expired": async (page) => {
    await signIn(page, "nobody");
    await expect(mistake(page)).toBeVisible();
    // Like the back button: the address of a step that is not the current one.
    const step = new URL(page.url());
    step.searchParams.delete("session_code");
    step.searchParams.set("execution", "00000000-0000-0000-0000-000000000000");
    await page.goto(step.href);
  },
  "logout-confirm": async (page) => {
    await signIn(page, await person());
    await page.waitForURL("**/?**");
    await signedOut(page);
  },
  info: async (page) => {
    // An application that does not have to be told about the end of the session.
    await open(page, { client_id: applications.steps });
    await page.locator("#username").fill(await person());
    await send(page);
    await page.locator("#password").fill(password);
    await send(page);
    await page.waitForURL("**/?**");
    await signedOut(page);
    await page.locator("#kc-logout").click();
    await page.locator("#kc-info-message").waitFor();
  },
  "frontchannel-logout": async (page) => {
    await page.route("**/signed-out-here?*", (route) =>
      route.fulfill({ contentType: "text/html", body: "" }),
    );
    await signIn(page, await person());
    await page.waitForURL("**/?**");
    await signedOut(page);
    await page.locator("#kc-logout").click();
  },
  "saml-post-form": async (page) => {
    // The application never answers, so the page stays.
    await page.route("**/stays-open", (route) =>
      route.fulfill({ status: 204 }),
    );
    const username = await person();
    await page.goto(
      `/realms/gopura/protocol/saml/clients/${applications.saml}`,
    );
    await page.locator("#username").fill(username);
    await page.locator("#password").fill(password);
    await send(page);
  },
  error: (page) => open(page, { client_id: "nobody-knows-it" }),
};

/** Pages that nobody can reach yet, with the reason. */
const unreachable: Record<string, string[]> = {
  "a mailbox must not be enough to replace the second factor": [
    "login-reset-otp",
  ],
  "people cannot register or delete themselves": [
    "register",
    "delete-account-confirm",
  ],
  "no other place to sign in is connected": [
    "idp-review-user-profile",
    "link-idp-action",
    "login-idp-link-confirm",
    "login-idp-link-confirm-override",
    "login-idp-link-email",
    "select-organization",
  ],
  "switched off in the realm": [
    "code",
    "login-oauth2-device-verify-user-code",
    "login-oid4vp",
    "login-passkeys-conditional-authenticate",
    "login-x509-info",
    "oid4vc-credential-offer",
    "terms",
    "update-email",
  ],
  "a part of other pages": [
    "buttons",
    "cli_splash",
    "divider",
    "field",
    "footer",
    "passkeys",
    "password-commons",
    "password-validation",
    "qr-code",
    "register-commons",
    "social-providers",
    "template",
    "user-profile-commons",
  ],
};

const template = (name: string) => name.split(" ")[0] ?? "";

// Hungarian addresses people informally.
const formal =
  /(?<!\p{L})(kérem|kérjük|ön|önt|önnek|kattintson|adja|írja|próbálja|jelentkezzen|válasszon|válassza|használja|telepítse|elfelejtette|szeretne|fiókja|jelszava|győződjön|tekintse|engedélyezi|adatait)(?!\p{L})/iu;

for (const language of ["en", "hu"] as const)
  test.describe(language, () => {
    // The pages follow the browser.
    test.use({ locale: language });

    for (const [name, visit] of Object.entries(pages))
      test(`sign-in page ${name}`, async ({ page, problems }) => {
        if (template(name) === "error") problems.allow(/status of 400/);
        await visit(page);
        await expect(page.locator("body")).toHaveAttribute(
          "data-page-id",
          `login-${template(name)}`,
        );
        await expect(page.locator("html")).toHaveAttribute("lang", language);
        await page.evaluate(() => document.fonts.ready);
        if (process.env["SHOTS"])
          for (const colorScheme of ["dark", "light"] as const)
            for (const [width, height] of [
              [1440, 900],
              [1024, 768],
              [390, 844],
            ] as const) {
              await page.emulateMedia({ colorScheme });
              await page.setViewportSize({ width, height });
              await page.screenshot({
                path: `${process.env["SHOTS"]}/${name.replaceAll(" ", "_")}-${language}-${colorScheme}-${String(width)}.png`,
                fullPage: true,
              });
            }

        // Everything that a person can see or hear.
        const words = await page.evaluate(() =>
          [
            document.title,
            document.body.innerText,
            ...[...document.querySelectorAll("*")].flatMap((element) =>
              ["alt", "aria-label", "placeholder", "title", "value"].map(
                (name) => element.getAttribute(name) ?? "",
              ),
            ),
          ].join("\n"),
        );
        expect(words).not.toMatch(/keycloak/i);
        if (language === "hu") expect(words).not.toMatch(formal);

        for (const colorScheme of ["dark", "light"] as const) {
          await page.emulateMedia({ colorScheme });
          await expect(page.locator("html")).toHaveClass(
            new RegExp(colorScheme),
          );
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect
            .soft(
              violations.map(
                ({ id, nodes }) =>
                  `${id}: ${nodes.map(({ html }) => html).join(" ")}`,
              ),
              colorScheme,
            )
            .toEqual([]);
        }

        await page.setViewportSize({ width: 320, height: 640 });
        const wide = await page.evaluate(() =>
          document.documentElement.scrollWidth <= innerWidth
            ? []
            : [...document.querySelectorAll("body *")]
                .filter(
                  (element) =>
                    element.getBoundingClientRect().right > innerWidth,
                )
                .map(({ tagName, className }) => `${tagName} ${className}`),
        );
        expect.soft(wide, "wider than a small phone").toEqual([]);
      });
  });

test("the words beside a box tick it and do not send the form", async ({
  page,
}) => {
  await pages["login-recovery-authn-code-config"]?.(page);
  await page.locator("#kcRecoveryCodesConfirmationCheck").check();
  await page.getByText("Sign out from other devices").click();
  await expect(
    page.getByRole("checkbox", { name: "Sign out from other devices" }),
  ).toBeChecked();
});

test("another way to sign in can be chosen with the keyboard", async ({
  page,
}) => {
  await pages["select-authenticator"]?.(page);
  await page.getByRole("button", { name: "Recovery code" }).press("Enter");
  await expect(page.locator("body")).toHaveAttribute(
    "data-page-id",
    "login-login-recovery-authn-code-input",
  );
});

test("one of two devices can be chosen with the keyboard", async ({ page }) => {
  await pages["login-otp with two devices"]?.(page);
  const phone = page.getByRole("button", { name: "Phone" });
  const tablet = page.getByRole("button", { name: "Tablet" });
  await expect(phone).toHaveAttribute("aria-pressed", "true");
  const before = await page.locator("#selectedCredentialId").inputValue();
  await tablet.press(" ");
  await expect(tablet).toHaveAttribute("aria-pressed", "true");
  await expect(phone).toHaveAttribute("aria-pressed", "false");
  await expect(page.locator("#selectedCredentialId")).not.toHaveValue(before);
});

test("somebody who can only read the mailbox does not get in", async ({
  page,
}) => {
  const username = await person(withOtp);
  await forget(page, username);
  await page.goto(link(await message(addressOf(username))));
  const chosen = "another long password";
  await page.locator("#password-new").fill(chosen);
  await page.locator("#password-confirm").fill(chosen);
  await send(page);
  // No new second factor, and no session either.
  await expect(page.locator("body")).toHaveAttribute(
    "data-page-id",
    "login-info",
  );
  await open(page);
  await page.locator("#username").fill(username);
  await page.locator("#password").fill(chosen);
  await send(page);
  await expect(page.locator("#otp")).toBeVisible();
});

test("no page tells whether an account exists", async ({ page }) => {
  const known = await person();
  const words = async (name: string) => {
    await forget(page, name);
    return page.locator("main").innerText();
  };
  const unknown = `nobody-${randomUUID()}`;
  const answer = await words(unknown);
  expect((await words(known)).replaceAll(known, unknown)).toBe(answer);
  expect(await received(addressOf(unknown))).toEqual([]);
});

for (const language of ["en", "hu"] as const)
  test.describe(language, () => {
    test.use({ locale: language });

    /** How to make the engine send a mail, named after its texts. */
    const mails: Record<string, (page: Page) => Promise<string>> = {
      passwordReset: async (page) => {
        const username = await person();
        await forget(page, username);
        return username;
      },
      emailVerification: async (page) => {
        const username = await person({ requiredActions: ["VERIFY_EMAIL"] });
        await signIn(page, username);
        return username;
      },
      executeActions: async () => {
        const username = await person({ attributes: { locale: [language] } });
        await ask(username, "UPDATE_PASSWORD", "webauthn-register");
        return username;
      },
    };
    for (const [name, cause] of Object.entries(mails))
      test(`mail ${name}`, async ({ page }) => {
        const mail = await message(addressOf(await cause(page)));
        const texts = (
          JSON.parse(
            readFileSync(`../locales/${language}/sign-in-mail.json`, "utf8"),
          ) as Record<string, Record<string, string>>
        )[name];
        expect(mail.Subject).toBe(texts?.["subject"]);
        expect(mail.From).toMatchObject({
          Name: "Gopura",
          Address: "gopura@example.org",
        });
        // An address of another host would tell it who reads the mail, and when.
        expect(
          [...mail.HTML.matchAll(/(?:https?:)?\/\/[^/"]+/g)].map(
            ([address]) => address,
          ),
        ).toEqual([base]);
        expect(mail.Text).toContain(link(mail));
        await page.setContent(mail.HTML);
        if (process.env["SHOTS"])
          for (const width of [1024, 390]) {
            await page.setViewportSize({ width, height: 560 });
            await page.screenshot({
              path: `${process.env["SHOTS"]}/mail-${name}-${language}-${String(width)}.png`,
            });
          }
        const words = `${mail.Subject} ${mail.Text} ${await page.locator("body").innerText()}`;
        expect(words).toContain(texts?.["note"]);
        expect(words).not.toMatch(/keycloak|requiredAction|[{}]/i);
        if (language === "hu") expect(words).not.toMatch(formal);
        const button = page.getByRole("link", {
          name: texts?.["button"] ?? "",
        });
        await expect(button).toHaveCSS("background-color", "rgb(15, 118, 110)");
        // The engine removes some styles, and the button must still not lie on the text above.
        const above = await page.locator("p").nth(1).boundingBox();
        const place = await button.boundingBox();
        expect(place?.y).toBeGreaterThan(
          (above?.y ?? 0) + (above?.height ?? 0) + 8,
        );
        const { violations } = await new AxeBuilder({ page })
          // A mail is no page of its own, and its frame comes from the engine.
          .disableRules(["document-title", "landmark-one-main", "region"])
          .analyze();
        expect(violations.map(({ id }) => id)).toEqual([]);
      });
  });

test("the application can ask for a language", async ({ page }) => {
  await open(page, { ui_locales: "hu" });
  await expect(page.locator("html")).toHaveAttribute("lang", "hu");
});

test("the choice between dark and light in the portal counts here too", async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: "light" });
  await page.goto("/");
  await page.evaluate(() => {
    localStorage.setItem("theme", "dark");
  });
  await open(page);
  await expect(page.locator("body")).toHaveCSS(
    "background-color",
    "rgb(10, 12, 15)",
  );
});

test("every page of the sign-in engine is visited, or named with a reason", () => {
  const folder = mkdtempSync(join(tmpdir(), "pages."));
  const docker = (...parameters: string[]) =>
    execFileSync("docker", parameters, { encoding: "utf8" }).trim();
  const container = docker("create", "gopura-keycloak:local");
  try {
    docker("cp", `${container}:/opt/keycloak/lib/lib/main/.`, folder);
    const [archive] = execFileSync("find", [
      folder,
      "-name",
      "org.keycloak.keycloak-themes-2*",
    ])
      .toString()
      .split("\n");
    // The names in an archive are not compressed.
    const names = readFileSync(archive ?? "", "latin1").matchAll(
      /theme\/(?:base|keycloak\.v2)\/login\/([\w-]+)\.ftl/g,
    );
    const known = [
      ...Object.keys(pages).map(template),
      ...Object.values(unreachable).flat(),
    ];
    expect([...new Set(known)].sort()).toEqual(
      [...new Set([...names].map(([, name]) => name))].sort(),
    );
  } finally {
    docker("rm", container);
    rmSync(folder, { recursive: true });
  }
});
