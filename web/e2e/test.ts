import { test as base } from "@playwright/test";

export { expect } from "@playwright/test";

/**
 * Every test fails if the page contacts another host, breaks the content security policy or reports an error.
 * Import "test" from here, not from Playwright.
 */
export const test = base.extend<{
  problems: { allow: (message: RegExp) => void };
}>({
  problems: [
    async ({ page, baseURL }, use) => {
      const problems: string[] = [];
      const allowed: RegExp[] = [];
      const own = new URL(baseURL ?? "").host;
      page.on("request", (request) => {
        const url = new URL(request.url());
        if (url.host !== own)
          problems.push(`request to another address: ${request.url()}`);
      });
      // A violation of the policy is reported in the console too.
      page.on("console", (message) => {
        if (message.type() === "error" || message.type() === "warning")
          problems.push(message.text());
      });
      page.on("pageerror", (error) => problems.push(String(error)));
      await use({ allow: (message) => allowed.push(message) });
      base
        .expect(
          problems.filter(
            (problem) => !allowed.some((message) => message.test(problem)),
          ),
        )
        .toEqual([]);
    },
    { auto: true },
  ],
});
