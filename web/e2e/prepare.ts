import { administer } from "./engine";

/** The applications of the tests. */
export const applications = {
  usual: "application-of-e2e",
  // Asks the person before it gets anything.
  consent: "consent-of-e2e",
  // Asks for the name first and for the password on a second page.
  steps: "steps-of-e2e",
  saml: "saml-of-e2e",
};

/** The address of the installation. */
export const base = `http://localhost:${process.env["E2E_PORT"] ?? "38481"}`;

/** Runs once before all tests: applications, and every kind of second factor allowed. */
export default async function prepare() {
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
  const flows = (await administer("GET", "/authentication/flows")) as {
    id: string;
    alias: string;
  }[];

  for (const execution of await executions("browser"))
    if (
      ["webauthn-authenticator", "auth-recovery-authn-code-form"].includes(
        execution.providerId ?? "",
      )
    )
      await require("browser", execution, "ALTERNATIVE");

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
  await administer("POST", "/clients", {
    ...client,
    clientId: applications.steps,
    authenticationFlowBindingOverrides: {
      browser: flows.find((flow) => flow.alias === "steps")?.id,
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
