import { type Page, test as base } from "@playwright/test";

export { expect } from "@playwright/test";

/**
 * Every test fails if the page contacts another host, breaks the content security policy or reports an error.
 * Import "test" from here, not from Playwright.
 */
export const test = base.extend<{
  problems: {
    allow: (message: RegExp) => void;
    /** For a page that the test opens itself. */
    watch: (page: Page) => void;
  };
  /** Whether the portal really stores the theme and the language. Most tests share one person, and would disturb each other. */
  storesSettings: boolean;
  settings: undefined;
}>({
  storesSettings: [false, { option: true }],
  settings: [
    async ({ context, storesSettings }, use) => {
      if (!storesSettings)
        await context.route("**/api/v1/session/settings", (route) =>
          route.fulfill({ status: 204 }),
        );
      await use(undefined);
    },
    { auto: true },
  ],
  problems: [
    async ({ page, baseURL }, use) => {
      const problems: string[] = [];
      const allowed: RegExp[] = [];
      const own = new URL(baseURL ?? "").host;
      const watch = (page: Page) => {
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
      };
      watch(page);
      await use({ allow: (message) => allowed.push(message), watch });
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

/**
 * Waits for the end of the animations. While they run, the focus can take another way, and colors are
 * half transparent.
 */
export const settled = (page: Page) =>
  page.evaluate(async () => {
    await Promise.allSettled(
      document.getAnimations().map((animation) => animation.finished),
    );
  });
