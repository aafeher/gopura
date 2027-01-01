// What people ask for and what they have: the catalog, the form, their requests and their access.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Schemas = components["schemas"];

test.use({ storageState: signedIn });

const rows = (page: Page) => page.locator("main li a[data-entry]");
const title = (page: Page) => page.locator("[data-title]").last();
const field = (page: Page, name: string) =>
  page.locator("form").getByLabel(name, { exact: true });
const send = (page: Page) => page.getByRole("button", { name: "Send request" });
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
const today = "2027-03-10";

const catalog: Schemas["Catalog"] = {
  today,
  applications: [
    {
      id: id(10),
      key: "wiki",
      name: { en: "Wiki", hu: "Tudástár" },
      description: { en: "What everybody should know.\nAnd more." },
      roles: [
        {
          id: id(1),
          name: { en: "Reader", hu: "Olvasó" },
          description: { en: "Reads all pages." },
          firstDay: today,
          latestDay: "2027-06-08",
          excludedBy: [],
        },
        {
          id: id(2),
          name: { en: "Writer", hu: "Szerkesztő" },
          description: {},
          firstDay: today,
          latestDay: "2027-06-08",
          excludedBy: [],
          pendingId: id(30),
        },
      ],
    },
    {
      id: id(11),
      key: "arviz",
      name: { en: "Árvíz" },
      description: {},
      roles: [
        {
          id: id(3),
          name: { en: "Administrator" },
          description: {},
          firstDay: "2027-03-21",
          latestDay: "2037-03-07",
          excludedBy: [
            {
              role: {
                id: id(2),
                name: { en: "Writer", hu: "Szerkesztő" },
                application: { id: id(10), name: { en: "Wiki" } },
              },
              reason: "Nobody checks what they have written themselves.",
            },
          ],
          heldUntil: "2027-03-20",
        },
      ],
    },
  ],
};
const wiki = { id: id(10), name: { en: "Wiki", hu: "Tudástár" } };
const reader = { id: id(1), name: { en: "Reader", hu: "Olvasó" } };
const pending: Schemas["AccessRequest"] = {
  id: id(30),
  application: wiki,
  role: { id: id(2), name: { en: "Writer", hu: "Szerkesztő" } },
  reason: "I write the page about the holidays.\nUntil summer.",
  lastDay: "2027-06-01",
  status: "pending",
  createdAt: "2027-03-09T10:00:00Z",
  waitsFor: { id: id(40), displayName: "Jane Doe", username: "jane" },
  passedOn: false,
  step: 1,
  steps: 1,
  decisions: [],
};
const requests: Schemas["AccessRequest"][] = [
  pending,
  {
    ...pending,
    id: id(31),
    role: reader,
    status: "rejected",
    closedAt: "2027-03-08T10:00:00Z",
    decisions: [
      {
        by: { id: id(40), displayName: "Jane Doe", username: "jane" },
        result: "reject",
        comment: "The public pages are enough for that.",
        at: "2027-03-08T10:00:00Z",
      },
    ],
  },
];
const access = (number: number, since: string, lastDay: string) => ({
  id: id(number),
  application: wiki,
  url: "https://wiki.test/",
  role: reader,
  since,
  lastDay,
  status: "active" as const,
  extendable: false,
});
const assignments: Schemas["Assignment"][] = [
  access(20, "2027-01-01T10:00:00Z", "2027-08-10"),
  {
    ...access(21, "2027-01-01T10:00:00Z", "2027-03-20"),
    extendable: true,
  },
  { ...access(22, "2027-03-10T10:00:00Z", "2027-06-01"), status: "settingUp" },
  { ...access(23, "2027-03-01T10:00:00Z", "2027-06-01"), status: "retired" },
];

interface Answers {
  catalog?: Schemas["Catalog"];
  requests?: Schemas["AccessRequest"][];
  assignments?: Schemas["Assignment"][];
}
/** Answers in the place of the portal. */
async function pretend(page: Page, answers: Answers = {}) {
  await page.route("**/api/v1/requestable-roles", (route) =>
    route.fulfill({ json: answers.catalog ?? catalog }),
  );
  await page.route("**/api/v1/access-requests", (route) =>
    route.fulfill({ json: { requests: answers.requests ?? requests } }),
  );
  await page.route("**/api/v1/assignments", (route) =>
    route.fulfill({
      json: { today, assignments: answers.assignments ?? assignments },
    }),
  );
}

test("somebody asks for a role, and has it when it is approved", async ({
  page,
  browser,
  baseURL,
}) => {
  const administrator = await browser.newContext({
    storageState: administratorSession,
  });
  const headers = { Origin: baseURL ?? "" };
  const key = `wiki-${randomUUID().slice(0, 8)}`;
  const added = await administrator.request.post("/api/v1/applications", {
    headers,
    data: {
      key,
      name: { en: key },
      url: "https://wiki.test/",
      redirectUris: ["https://wiki.test/callback"],
      roles: [
        {
          key: "reader",
          name: { en: "Reader" },
          requestable: true,
          critical: false,
          approvers: [{ kind: "manager" }],
        },
      ],
    },
  });
  expect(added.status()).toBe(201);

  await page.goto(`/request?search=${key}`);
  await expect(rows(page)).toHaveCount(1);
  await rows(page).click();
  await expect(title(page)).toHaveText(`${key}: Reader`);
  await field(page, "Reason").fill("I look things up.");
  const latest = await field(page, "Last day").getAttribute("max");
  await field(page, "Last day").fill(latest ?? "");
  await send(page).click();
  await expect(page.getByText("You have requested this role.")).toBeVisible();
  await expect(title(page)).toBeFocused();
  await expect(rows(page)).toContainText("Waiting");

  await page.locator("main").getByRole("link", { name: "My access" }).click();
  const request = page
    .getByRole("listitem")
    .filter({ hasText: key })
    .filter({ hasText: "I look things up." });
  // Nobody is their manager, and the application has no owner.
  await expect(request).toContainText("An administrator decides about it.");

  const waiting = (await (
    await administrator.request.get("/api/v1/approvals")
  ).json()) as Schemas["ApprovalList"];
  const mine = waiting.approvals.find(
    ({ application }) => application.name["en"] === key,
  );
  const decided = await administrator.request.post(
    `/api/v1/access-requests/${mine?.id ?? ""}/decision`,
    { headers, data: { step: 1, result: "approve", comment: "Welcome" } },
  );
  expect(decided.status()).toBe(204);
  await administrator.close();

  await page.reload();
  await expect(request).toContainText("Approved by Dóra Nagy");
  await expect(request).toContainText("Welcome");
  const held = page
    .getByRole("region", { name: "My access" })
    .getByRole("listitem")
    .filter({ hasText: key });
  await expect(held).toContainText("Reader");
  await expect(held.getByRole("link", { name: "Open" })).toHaveAttribute(
    "href",
    "https://wiki.test/",
  );
  // The page looks again by itself until the sign-in engine knows it.
  await expect(held).not.toContainText("Being set up");
});

test("the catalog is searched in every language, and says what somebody has", async ({
  page,
}) => {
  await pretend(page);
  await page.goto("/request");
  await expect(rows(page)).toHaveText([
    /Árvíz\s*Administrator\s*You have it/,
    /Wiki\s*Reader$/,
    /Wiki\s*Writer\s*Waiting/,
  ]);
  const search = page.getByRole("searchbox");
  await search.fill("arviz");
  await expect(rows(page)).toHaveCount(1);
  await rows(page).click();
  await expect(page.getByText("You have this role")).toContainText(
    "Mar 20, 2027",
  );
  await search.fill("tudastar olvaso");
  await expect(rows(page)).toHaveText([/Reader/]);
  await expect(page).toHaveURL(/search=tudastar/);
  await search.fill("nothing like this");
  await expect(page.getByText("No application or role matches")).toBeVisible();
});

test("the form says what is missing, and asks before it is lost", async ({
  page,
  problems,
}) => {
  await pretend(page);
  await page.goto(`/request/${id(1)}`);
  await send(page).click();
  await expect(page.locator("[aria-invalid=true]")).toHaveCount(2);
  await expect(field(page, "Reason")).toBeFocused();

  await field(page, "Reason").fill("I look things up.");
  const wrongDay = page.getByText(
    "Choose a day from this period: Mar 10, 2027 – Jun 8, 2027",
  );
  for (const day of ["2027-07-01", "2027-03-09"]) {
    await field(page, "Last day").fill(day);
    await send(page).click();
    await expect(field(page, "Last day")).toBeFocused();
    await expect(wrongDay).toBeVisible();
  }
  // The rules may have changed since the page was loaded.
  await field(page, "Last day").fill("2027-06-01");
  problems.allow(/422|409/);
  await page.route("**/api/v1/access-requests", (route) =>
    route.fulfill({
      status: 422,
      contentType: "application/problem+json",
      json: {
        status: 422,
        title: "",
        code: "request.invalid",
        errors: [{ location: "body.lastDay" }],
      },
    }),
  );
  await send(page).click();
  await expect(field(page, "Last day")).toBeFocused();
  await expect(wrongDay).toBeVisible();
  await expect(field(page, "Reason")).toHaveValue("I look things up.");

  await page.route("**/api/v1/access-requests", (route) =>
    route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "access.nobody_decides" },
    }),
  );
  await page.keyboard.press("Control+Enter");
  await expect(page.getByRole("alert")).toContainText("Nobody could decide");

  await rows(page).first().click();
  await expect(
    page.getByRole("dialog", { name: "Discard what you entered?" }),
  ).toBeVisible();
});

test("a role that cannot be requested says so", async ({ page }) => {
  await pretend(page);
  await page.goto(`/request/${id(99)}`);
  await expect(page.getByText("This role cannot be requested")).toBeVisible();
  await expect(page.locator("form")).toHaveCount(0);
});

test("whoever has a role that excludes another one reads why", async ({
  page,
}) => {
  await pretend(page);
  await page.goto(`/request/${id(3)}`);
  await expect(
    page.getByText("You have the role Wiki: Writer, and nobody may have both."),
  ).toBeVisible();
  await expect(
    page.getByText("Nobody checks what they have written themselves."),
  ).toBeVisible();
  await expect(page.locator("form")).toHaveCount(0);
  await expect(page.getByText("You can ask for more time")).toHaveCount(0);
});

test("a request is taken back after a question", async ({ page }) => {
  const answers: Answers = {};
  await pretend(page, answers);
  let cancelled = 0;
  await page.route(
    `**/api/v1/access-requests/${pending.id}/cancellation`,
    (route) => {
      cancelled++;
      const closed = {
        ...pending,
        status: "cancelled" as const,
        closedAt: "2027-03-10T10:00:00Z",
      };
      answers.requests = [closed];
      return route.fulfill({ json: closed });
    },
  );
  await page.goto("/access");
  await expect(page.getByText("Jane Doe decides about it.")).toBeVisible();
  await expect(page.getByText("The public pages are enough")).toBeVisible();
  await page.getByRole("button", { name: "Take back" }).click();
  const question = page.getByRole("dialog", {
    name: "Take back the request for Wiki: Writer?",
  });
  await expect(question).toBeVisible();
  expect(cancelled).toBe(0);
  await question.getByRole("button", { name: "Take back" }).click();
  await expect(question).toBeHidden();
  expect(cancelled).toBe(1);
  await expect(page.getByText("Closed without a result")).toBeVisible();
  await expect(page.getByRole("button", { name: "Take back" })).toHaveCount(0);
  await expect(page.locator("main li").last()).toBeFocused();
});

test("a request with several steps says how far it is", async ({ page }) => {
  await pretend(page, {
    requests: [
      {
        ...pending,
        passedOn: true,
        step: 2,
        steps: 2,
        decisions: [
          {
            by: { id: id(41), displayName: "Max Boss", username: "max" },
            result: "approve",
            comment: "Fine with me.",
            at: "2027-03-09T12:00:00Z",
          },
        ],
      },
    ],
  });
  await page.goto("/access");
  await expect(
    page.getByText("Step 2 of 2: Jane Doe decides about it."),
  ).toBeVisible();
  await expect(page.getByText(/^Approved by Max Boss, /)).toBeVisible();
  await expect(page.getByText("Fine with me.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Take back" })).toBeVisible();
  await expect(
    page.getByText("Nobody has decided for a week, so others were asked too."),
  ).toBeVisible();
});

test("whoever takes a request back too late reads why", async ({
  page,
  problems,
}) => {
  problems.allow(/409/);
  const answers: Answers = {};
  await pretend(page, answers);
  await page.route("**/api/v1/access-requests/*/cancellation", (route) => {
    answers.requests = [
      { ...pending, status: "approved", closedAt: "2027-03-10T10:00:00Z" },
    ];
    return route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "access.request_closed" },
    });
  });
  await page.goto("/access");
  await page.getByRole("button", { name: "Take back" }).click();
  const question = page.getByRole("dialog");
  await question.getByRole("button", { name: "Take back" }).click();
  await expect(question.getByRole("alert")).toContainText("closed already");
  await question.getByRole("button", { name: "Cancel" }).click();
  await expect(question).toBeHidden();
  await expect(page.getByRole("button", { name: "Take back" })).toHaveCount(0);
});

test("a role that was requested elsewhere leaves nothing to discard", async ({
  page,
  problems,
}) => {
  problems.allow(/409/);
  const answers: Answers = {};
  await pretend(page, answers);
  await page.goto(`/request/${id(1)}`);
  await field(page, "Reason").fill("I look things up.");
  await field(page, "Last day").fill("2027-06-01");
  await page.route("**/api/v1/access-requests", (route) => {
    const [wikiPages, ...others] = catalog.applications;
    if (!wikiPages) return route.abort();
    answers.catalog = {
      ...catalog,
      applications: [
        {
          ...wikiPages,
          roles: wikiPages.roles.map((role) => ({
            ...role,
            pendingId: id(30),
          })),
        },
        ...others,
      ],
    };
    return route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "access.already_requested" },
    });
  });
  await send(page).click();
  await expect(page.getByText("You have requested this role.")).toBeVisible();
  await expect(title(page)).toBeFocused();
  await rows(page).first().click();
  await expect(page).toHaveURL(`/request/${id(3)}`);
  await expect(page.getByRole("dialog")).toHaveCount(0);
});

test("more requests come page by page", async ({ page }) => {
  await pretend(page);
  await page.route("**/api/v1/access-requests*", (route) =>
    route.fulfill({
      json: route.request().url().includes("cursor=")
        ? { requests: requests.slice(1) }
        : { requests: requests.slice(0, 1), next: "more" },
    }),
  );
  await page.goto("/access");
  await page.getByRole("button", { name: "Show more" }).click();
  const second = page
    .getByRole("region", { name: "My requests" })
    .getByRole("listitem")
    .nth(1);
  await expect(second).toBeFocused();
  await expect(second).toContainText("Rejected");
  await expect(page.getByRole("button", { name: "Show more" })).toHaveCount(0);
});

test("the access says how long it lasts", async ({ page }) => {
  await pretend(page);
  await page.goto("/access");
  await expect(
    page.getByRole("region", { name: "My access" }).getByRole("listitem"),
  ).toHaveText([
    /153 days left/,
    /10 days left/,
    /Being set up.*83 days left/s,
    /Retired.*83 days left/s,
  ]);
  // The other two let nobody in.
  await expect(page.getByRole("link", { name: "Open" })).toHaveCount(2);
});

test("whoever has a role can ask for more time", async ({ page }) => {
  const role = {
    ...reader,
    description: {},
    firstDay: "2027-03-21",
    latestDay: "2027-06-08",
    excludedBy: [],
    heldUntil: "2027-03-20",
  };
  const show = async (now: Schemas["RequestableRole"]) => {
    await page.unrouteAll({ behavior: "wait" });
    await pretend(page, {
      catalog: {
        today,
        applications: [{ ...wiki, key: "wiki", description: {}, roles: [now] }],
      },
    });
  };
  await show(role);
  await page.goto("/access");
  await page.getByRole("link", { name: "Extend Wiki: Reader" }).click();
  await expect(page.getByText("You have this role")).toContainText(
    "request that here",
  );
  const day = page.getByLabel("Last day");
  await expect(day).toHaveAttribute("min", "2027-03-21");
  await field(page, "Reason").fill("The report is not finished.");
  // The last day that they have already.
  await day.fill("2027-03-20");
  await send(page).click();
  await expect(page.getByText("Choose a day from this period")).toContainText(
    "Mar 21, 2027",
  );
  await expect(day).toBeFocused();

  await show({ ...role, latestDay: "2027-03-20" });
  await page.goto(`/request/${id(1)}`);
  await expect(page.getByText("cannot last any longer")).toBeVisible();
  await expect(page.locator("form")).toHaveCount(0);

  await show({ ...role, pendingId: id(30) });
  await page.goto(`/request/${id(1)}`);
  await expect(page.getByText("You have this role")).toBeVisible();
  await expect(page.getByText("You have requested this role")).toBeVisible();
  await expect(page.locator("form")).toHaveCount(0);
  await expect(rows(page)).toHaveText([/Waiting/]);
});

test("without anything the pages say what to do", async ({ page }) => {
  await pretend(page, {
    catalog: { today, applications: [] },
    requests: [],
    assignments: [],
  });
  await page.goto("/access");
  await expect(page.getByText("You have no access yet.")).toBeVisible();
  await page
    .locator("main")
    .getByRole("link", { name: "Request access" })
    .click();
  await expect(
    page.getByText("There is nothing to request yet."),
  ).toBeVisible();
});

test("a list that cannot be loaded can be asked for again", async ({
  page,
  problems,
}) => {
  problems.allow(/500/);
  await pretend(page);
  const broken = [
    "**/api/v1/requestable-roles",
    "**/api/v1/assignments",
    "**/api/v1/access-requests",
  ];
  for (const path of broken)
    await page.route(path, (route) =>
      route.fulfill({
        status: 500,
        contentType: "application/problem+json",
        json: { status: 500, title: "", code: "server.failed" },
      }),
    );
  await page.goto("/access");
  await expect(page.getByRole("alert")).toHaveCount(2);
  await page.goto(`/request/${id(1)}`);
  await expect(page.locator("section").getByRole("alert")).toBeVisible();
  for (const path of broken) await page.unroute(path);
  await pretend(page);
  await page
    .locator("section")
    .getByRole("button", { name: "Try again" })
    .click();
  await expect(send(page)).toBeVisible();
});

const views = {
  catalog: "/request",
  form: `/request/${id(1)}`,
  mistakes: `/request/${id(1)}`,
  pending: `/request/${id(2)}`,
  held: `/request/${id(3)}`,
  access: "/access",
};

for (const language of ["en", "hu"]) {
  for (const colorScheme of ["dark", "light"] as const) {
    for (const [name, path] of Object.entries(views))
      test(`${name} fits and is accessible: ${language}, ${colorScheme}`, async ({
        page,
      }) => {
        await page.emulateMedia({ colorScheme });
        await page.addInitScript((tag) => {
          localStorage.setItem("language", tag);
        }, language);
        await pretend(page);
        await page.goto(path);
        await expect(title(page)).toBeVisible();
        await expect(page.locator("main ul > li")).toHaveCount(
          // What excludes the role is a list too.
          { access: 6, held: 4 }[name] ?? 3,
        );
        if (name === "mistakes") {
          await page.locator("form [type=submit]").click();
          await expect(page.locator("[aria-invalid=true]")).toHaveCount(2);
        }
        for (const width of [1440, 1024, 390, 320]) {
          await page.setViewportSize({ width, height: 800 });
          await settled(page);
          expect(
            await page.evaluate(
              () => document.documentElement.scrollWidth - innerWidth,
            ),
            `${name} at ${String(width)} px`,
          ).toBeLessThanOrEqual(0);
          if (process.env["SHOTS"])
            await page.screenshot({
              path: `${process.env["SHOTS"]}/access-${name}-${language}-${colorScheme}-${String(width)}.png`,
              fullPage: true,
            });
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      });
  }
}
