import { chromium, type Page } from "@playwright/test";

import { administer } from "./engine";
import {
  administratorSession,
  password,
  person,
  signedIn,
  signIn,
} from "./people";
import { totp } from "./totp";

/** The applications of the tests. */
export const applications = {
  usual: "application-of-e2e",
  // Asks the person before it gets anything.
  consent: "consent-of-e2e",
  // Asks for the name first and for the password on a second page.
  steps: "steps-of-e2e",
  // Accepts every kind of second factor, and only from those who have one.
  factors: "factors-of-e2e",
  saml: "saml-of-e2e",
};

/** The address of the installation. */
export const base = `http://localhost:${process.env["E2E_PORT"] ?? "28481"}`;

/** Runs once before all tests. */
export default async function prepare() {
  // Tasks that are switched off, but whose pages exist.
  for (const alias of ["webauthn-register", "CONFIGURE_RECOVERY_AUTHN_CODES"]) {
    const path = `/authentication/required-actions/${alias}`;
    const task = (await administer("GET", path)) as object;
    await administer("PUT", path, { ...task, enabled: true });
  }
  await administer("POST", "/authentication/flows", {
    alias: "steps",
    providerId: "basic-flow",
    topLevel: true,
    builtIn: false,
  });
  for (const provider of ["auth-username-form", "auth-password-form"])
    await administer(
      "POST",
      "/authentication/flows/steps/executions/execution",
      { provider },
    );
  for (const execution of await executions("steps"))
    await require("steps", execution, "REQUIRED");
  await administer("POST", "/authentication/flows/browser/copy", {
    newName: "factors",
  });
  for (const execution of await executions("factors"))
    switch (execution.providerId) {
      case "conditional-user-configured":
        await require("factors", execution, "REQUIRED");
        break;
      case "auth-otp-form":
      case "webauthn-authenticator":
      case "auth-recovery-authn-code-form":
        await require("factors", execution, "ALTERNATIVE");
    }
  const flows = (await administer("GET", "/authentication/flows")) as {
    id: string;
    alias: string;
  }[];
  // Some people sign in more often than their app has a new code. The engine ignores this without the other settings.
  await administer("PUT", "", {
    otpPolicyCodeReusable: true,
    otpPolicyType: "totp",
    otpPolicyAlgorithm: "HmacSHA1",
    otpPolicyDigits: 6,
    otpPolicyInitialCounter: 0,
    otpPolicyLookAheadWindow: 1,
    otpPolicyPeriod: 30,
  });

  const client = {
    publicClient: true,
    // The tests open their own port.
    redirectUris: ["*"],
    attributes: { "post.logout.redirect.uris": "+" },
  };
  await administer("POST", "/clients", {
    ...client,
    clientId: applications.usual,
    name: "Wiki",
    baseUrl: "/",
    frontchannelLogout: true,
    attributes: {
      ...client.attributes,
      "frontchannel.logout.url": `${base}/signed-out-here`,
    },
  });
  await administer("POST", "/clients", {
    ...client,
    clientId: applications.consent,
    name: "Wiki",
    consentRequired: true,
    attributes: { tosUri: `${base}/terms`, policyUri: `${base}/privacy` },
  });
  for (const alias of ["steps", "factors"] as const)
    await administer("POST", "/clients", {
      ...client,
      clientId: applications[alias],
      authenticationFlowBindingOverrides: {
        browser: flows.find((flow) => flow.alias === alias)?.id,
      },
    });
  await administer("POST", "/clients", {
    clientId: applications.saml,
    protocol: "saml",
    redirectUris: ["*"],
    attributes: {
      saml_idp_initiated_sso_url_name: applications.saml,
      saml_assertion_consumer_url_post: `${base}/stays-open`,
      "saml.force.post.binding": "true",
      "saml.client.signature": "false",
    },
  });

  const browser = await chromium.launch();
  const page = await browser.newPage({ baseURL: base });
  await signIn(page, (await person()).username);
  const context = page.context();
  // The engine must not know the person: its tests begin with nobody signed in.
  await context.clearCookies({ name: /^(?!__Host-gopura-session$)/ });
  await context.storageState({ path: signedIn });

  const administrator = await (
    await browser.newContext({ baseURL: base })
  ).newPage();
  await signInFirst(administrator);
  await administrator.context().storageState({ path: administratorSession });
  await browser.close();
}

/** The first administrator sets up an app and replaces the start password. That is possible only once. */
async function signInFirst(page: Page) {
  const next = () => page.locator("[type=submit]:visible").first().click();
  await page.goto("/api/v1/sign-in");
  await page.locator("#username").fill("first");
  await page.locator("#password").fill("start-password-of-e2e");
  await next();
  const secret = await page.locator("#totpSecret").inputValue();
  await page.locator("#totp").fill(totp(secret));
  await next();
  await page.locator("#password-new").fill(password);
  await page.locator("#password-confirm").fill(password);
  await next();
  await page.waitForURL((url) => url.pathname === "/");
}

interface Execution {
  id: string;
  providerId?: string;
}

async function executions(flow: string) {
  return (await administer(
    "GET",
    `/authentication/flows/${flow}/executions`,
  )) as Execution[];
}

async function require(
  flow: string,
  execution: Execution,
  requirement: string,
) {
  await administer("PUT", `/authentication/flows/${flow}/executions`, {
    ...execution,
    requirement,
  });
}
