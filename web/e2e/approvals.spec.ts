// Whoever decides: the list, the details, the decision, and what the home page says about it.
import { randomUUID } from "node:crypto";

import AxeBuilder from "@axe-core/playwright";
import type { Page } from "@playwright/test";

import type { components } from "../src/api/generated/schema";
import { link, message } from "./mail";
import { administratorSession, signedIn } from "./people";
import { expect, settled, test } from "./test";

type Schemas = components["schemas"];

test.use({ storageState: signedIn });

const nav = (page: Page) =>
  page.getByRole("navigation", { name: "Main navigation" });
const rows = (page: Page) => page.locator("main li a[data-entry]");
const title = (page: Page) => page.locator("[data-title]").last();
const dialog = (page: Page) => page.getByRole("dialog");
const button = (page: Page, name: string) =>
  page.locator("section").getByRole("button", { name, exact: true });
const id = (number: number) =>
  `00000000-0000-4000-8000-${String(number).padStart(12, "0")}`;
const today = "2027-03-10";

const person = (number: number, username: string, displayName: string) => ({
  id: id(number),
  username,
  displayName,
});
const excluding = {
  role: {
    id: id(21),
    name: { en: "Payments", hu: "Kifizetések" },
    application: { id: id(12), name: { en: "Accounting", hu: "Könyvelés" } },
  },
  reason: "Nobody approves what they pay out themselves.",
};
const usual: Schemas["Approval"] = {
  id: id(1),
  person: person(40, "anna", "Anna Kovács-Szentgyörgyi"),
  application: { id: id(10), name: { en: "Wiki", hu: "Tudástár" } },
  role: { id: id(20), name: { en: "Reader", hu: "Olvasó" } },
  reason: "I look things up for the quarterly report.\nUntil summer.",
  lastDay: "2027-06-08",
  createdAt: "2027-03-08T10:00:00Z",
  retired: false,
  excludedBy: [],
  signInAgain: false,
  step: 1,
  steps: 1,
  decisions: [],
};
const approvals: Schemas["Approval"][] = [
  usual,
  {
    ...usual,
    id: id(2),
    person: person(41, "max", "Max Other"),
    heldUntil: "2027-03-12",
    lastDay: "2027-03-09",
    inPlaceOf: person(42, "jane", "Jane Doe"),
    excludedBy: [excluding],
    step: 2,
    steps: 3,
    decisions: [
      {
        by: person(44, "olga", "Olga Owner"),
        result: "approve",
        comment: "He needs it for the report.",
        at: "2027-03-08T12:00:00Z",
      },
    ],
  },
  {
    ...usual,
    id: id(3),
    person: person(43, "ida", "Ida Third"),
    application: { id: id(11), name: { en: "Old shop" } },
    retired: true,
  },
];
const access = (number: number, name: string, lastDay: string) => ({
  id: id(number),
  application: { id: id(number), name: { en: name } },
  url: "https://wiki.test/",
  role: usual.role,
  since: "2027-01-01T10:00:00Z",
  lastDay,
  status: "active" as const,
  extendable: false,
});

interface Answers {
  approvals: Schemas["Approval"][];
  assignments: Schemas["Assignment"][];
}
/** Answers in the place of the portal. What was decided is no longer in the list. */
async function pretend(page: Page, wanted: Partial<Answers> = {}) {
  const answers: Answers = {
    approvals,
    assignments: [
      access(50, "Chat", "2027-08-10"),
      access(51, "Backup", "2027-03-20"),
      access(52, "Archive", "2027-03-10"),
    ],
    ...wanted,
  };
  const decisions: unknown[] = [];
  await page.route("**/api/v1/approvals", (route) =>
    route.fulfill({ json: { today, approvals: answers.approvals } }),
  );
  await page.route("**/api/v1/assignments", (route) =>
    route.fulfill({ json: { today, assignments: answers.assignments } }),
  );
  await page.route("**/api/v1/access-requests/*/decision", (route) => {
    decisions.push(route.request().postDataJSON());
    answers.approvals = answers.approvals.filter(
      (one) => !route.request().url().includes(one.id),
    );
    return route.fulfill({ status: 204 });
  });
  return decisions;
}

test("an administrator decides, and the person has the role", async ({
  page,
  browser,
  baseURL,
}) => {
  const administrator = await browser.newContext({
    storageState: administratorSession,
  });
  const headers = { Origin: baseURL ?? "" };
  const key = `chat-${randomUUID().slice(0, 8)}`;
  const added = await administrator.request.post("/api/v1/applications", {
    headers,
    data: {
      key,
      name: { en: key },
      url: "https://chat.test/",
      redirectUris: ["https://chat.test/callback"],
      roles: [
        {
          key: "member",
          name: { en: "Member" },
          requestable: true,
          critical: false,
          approvers: [{ kind: "application_owner" }],
        },
      ],
    },
  });
  const { roles } = (await added.json()) as Schemas["ApplicationDetails"];
  const asked = await page.request.post("/api/v1/access-requests", {
    headers,
    data: {
      roleId: roles[0]?.id,
      reason: "To talk to the others",
      lastDay: new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
        .toISOString()
        .slice(0, 10),
    },
  });
  expect(asked.status()).toBe(201);
  const { id: request } = (await asked.json()) as Schemas["AccessRequest"];

  const session = await page.request.get("/api/v1/session");
  const { personId } = (await session.json()) as Schemas["CurrentSession"];
  const about = await administrator.request.get(`/api/v1/people/${personId}`);
  const { email = "" } = (await about.json()) as Schemas["PersonDetails"];

  // Whoever has asked cannot decide.
  await page.goto(`/approvals/${request}`);
  await expect(
    page.getByText("This request does not wait for you."),
  ).toBeVisible();

  // Nobody owns the application, so the administrators are told.
  const asks = await message("first@example.org", key);
  expect(link(asks)).toBe(`${baseURL ?? ""}/approvals/${request}`);
  expect(asks.Text).not.toContain("To talk to the others");
  const decides = await administrator.newPage();
  await decides.goto(link(asks));
  await expect(title(decides)).toHaveText(`${key}: Member`);
  await expect(decides.getByText("To talk to the others")).toBeVisible();
  await button(decides, "Approve").click();
  await dialog(decides).getByRole("button", { name: "Approve" }).click();
  await expect(dialog(decides)).toBeHidden();
  await expect(rows(decides)).toHaveCount(0);
  await administrator.close();

  await page.goto("/");
  const held = page.getByRole("listitem").filter({ hasText: key });
  await expect(held).toContainText("Member");
  await expect(held).not.toContainText("Being set up");

  const told = await message(email, key);
  expect(link(told)).toBe(`${baseURL ?? ""}/access`);
  for (const { Subject, HTML, Text } of [asks, told])
    expect(Subject + HTML + Text).not.toMatch(/keycloak/i);
});

test("nothing is decided without the dialog", async ({ page }) => {
  const decisions = await pretend(page);
  await page.goto("/approvals");
  await expect(
    nav(page).getByRole("link", { name: "Approvals, 3 open" }),
  ).toBeVisible();
  // The one that has waited longest is the first.
  await expect(rows(page)).toHaveText([/^Anna/, /^Max/, /^Ida/]);
  await rows(page).first().click();
  await expect(title(page)).toBeFocused();
  await page.keyboard.press("a");
  await expect(dialog(page)).toContainText("Approve the access for Anna");
  await expect(dialog(page).getByRole("textbox")).toBeFocused();
  // Here a letter is text.
  await page.keyboard.type("ra");
  await page.keyboard.press("Escape");
  await expect(dialog(page)).toBeHidden();
  expect(decisions).toEqual([]);

  await page.keyboard.press("a");
  await expect(dialog(page).getByRole("textbox")).toHaveValue("ra");
  await dialog(page).getByRole("textbox").fill("Welcome");
  await page.keyboard.press("Control+Enter");
  await expect(dialog(page)).toBeHidden();
  expect(decisions).toEqual([
    { step: 1, result: "approve", comment: "Welcome" },
  ]);
  await expect(page).toHaveURL("/approvals");
  await expect(rows(page)).toHaveCount(2);
  await expect(page.locator("h1")).toBeFocused();
  await expect(page.getByText("Approved", { exact: true })).toBeVisible();
  await expect(
    nav(page).getByRole("link", { name: "Approvals, 2 open" }),
  ).toBeVisible();
});

test("a decision under way can be neither closed nor turned around", async ({
  page,
}) => {
  await pretend(page);
  const sent: unknown[] = [];
  let answer: () => void = () => undefined;
  const wait = new Promise<void>((resolve) => (answer = resolve));
  await page.route("**/api/v1/access-requests/*/decision", async (route) => {
    sent.push(route.request().postDataJSON());
    await wait;
    await route.fallback();
  });
  await page.goto(`/approvals/${id(1)}`);
  await button(page, "Approve").click();
  await dialog(page).getByRole("button", { name: "Approve" }).click();
  await expect.poll(() => sent).toHaveLength(1);
  for (const key of ["Escape", "Control+Enter", "r", "j"])
    await page.keyboard.press(key);
  await expect(
    dialog(page).getByRole("button", { name: "Cancel" }),
  ).toBeDisabled();
  await expect(
    dialog(page).getByRole("button", { name: "Close" }),
  ).toBeDisabled();
  answer();
  await expect(dialog(page)).toBeHidden();
  await expect(page.getByText("Approved", { exact: true })).toBeVisible();
  expect(sent).toEqual([{ step: 1, result: "approve" }]);
});

test("whoever leaves during a decision hears of a failure", async ({
  page,
  problems,
}) => {
  problems.allow(/500/);
  await pretend(page);
  await page.goto("/approvals");
  await rows(page).first().click();
  let fail: () => void = () => undefined;
  const wait = new Promise<void>((resolve) => (fail = resolve));
  await page.route("**/api/v1/access-requests/*/decision", async (route) => {
    await wait;
    await route.fulfill({
      status: 500,
      contentType: "application/problem+json",
      json: { status: 500, title: "", code: "server.failed" },
    });
  });
  await button(page, "Approve").click();
  const sending = page.waitForRequest("**/decision");
  await dialog(page).getByRole("button", { name: "Approve" }).click();
  await sending;
  await page.goBack();
  await expect(page).toHaveURL("/approvals");
  fail();
  await expect(
    page.getByText("The decision was not sent: Anna Kovács-Szentgyörgyi", {
      exact: true,
    }),
  ).toBeVisible();
  await expect(rows(page)).toHaveCount(3);
});

test("a comment for an approval is no reason for a rejection", async ({
  page,
}) => {
  await pretend(page);
  await page.goto(`/approvals/${id(1)}`);
  await button(page, "Approve").click();
  await dialog(page).getByRole("textbox").fill("Welcome");
  await page.keyboard.press("Escape");
  await button(page, "Reject").click();
  await expect(dialog(page).getByRole("textbox")).toHaveValue("");
  await expect(dialog(page).getByRole("textbox")).toBeFocused();
});

test("the home page can ask again for what failed", async ({
  page,
  problems,
}) => {
  problems.allow(/500/);
  await pretend(page);
  await page.route("**/api/v1/approvals", (route) =>
    route.fulfill({
      status: 500,
      contentType: "application/problem+json",
      json: { status: 500, title: "", code: "server.failed" },
    }),
  );
  await page.goto("/");
  const waiting = page.getByRole("region", { name: "Waits for your decision" });
  await expect(waiting.getByRole("alert")).toBeVisible();
  await page.unroute("**/api/v1/approvals");
  await pretend(page);
  await waiting.getByRole("button", { name: "Try again" }).click();
  await expect(waiting.getByRole("listitem")).toHaveCount(3);
});

test("a rejection needs a reason", async ({ page }) => {
  const decisions = await pretend(page);
  await page.goto(`/approvals/${id(1)}`);
  await expect(button(page, "Reject")).toBeVisible();
  await page.keyboard.press("r");
  await dialog(page).getByRole("button", { name: "Reject" }).click();
  await expect(dialog(page)).toContainText("Write in a few words why.");
  await expect(dialog(page).getByRole("textbox")).toBeFocused();
  expect(decisions).toEqual([]);
  await dialog(page).getByRole("textbox").fill(" The public pages do. ");
  await dialog(page).getByRole("button", { name: "Reject" }).click();
  await expect(dialog(page)).toBeHidden();
  expect(decisions).toEqual([
    { step: 1, result: "reject", comment: "The public pages do." },
  ]);
});

test("what can only be rejected says why", async ({ page }) => {
  await pretend(page);
  for (const [number, reason] of [
    [2, "The last day has passed"],
    [3, "The application is retired"],
  ] as const) {
    await page.goto(`/approvals/${id(number)}`);
    await expect(page.getByText(reason)).toBeVisible();
    await expect(button(page, "Approve")).toHaveCount(0);
    await page.keyboard.press("a");
    await expect(dialog(page)).toHaveCount(0);
    await expect(button(page, "Reject")).toBeVisible();
  }
  await page.goto(`/approvals/${id(2)}`);
  await expect(page.getByText("Has it until")).toBeVisible();
  await expect(page.getByText("Mar 12, 2027")).toBeVisible();
  await expect(
    page.getByText("Jane Doe has to decide about it."),
  ).toBeVisible();
});

test("a role that excludes another one leaves only the rejection, in the last step", async ({
  page,
}) => {
  for (const steps of [1, 2]) {
    await pretend(page, {
      approvals: [{ ...usual, steps, excludedBy: [excluding] }],
    });
    await page.goto(`/approvals/${id(1)}`);
    await expect(
      page.getByText(
        "This person has the role Accounting: Payments, and nobody may have both.",
      ),
    ).toBeVisible();
    await expect(page.getByText(excluding.reason)).toBeVisible();
    await expect(page.getByText("Excluded by another role")).toBeVisible();
    await expect(button(page, "Approve")).toHaveCount(steps - 1);
    await page.keyboard.press("a");
    await expect(dialog(page)).toHaveCount(steps - 1);
    if (steps > 1) await page.keyboard.press("Escape");
    await expect(button(page, "Reject")).toBeVisible();
  }
});

test("a later step shows what was decided before", async ({ page }) => {
  const second = {
    ...usual,
    step: 2,
    steps: 3,
    decisions: approvals[1]?.decisions ?? [],
  };
  const decisions = await pretend(page, { approvals: [second, usual] });
  await page.goto(`/approvals/${id(1)}`);
  await expect(page.getByText("2 of 3")).toBeVisible();
  await expect(page.getByText(/^Approved by Olga Owner, /)).toBeVisible();
  await expect(page.getByText("He needs it for the report.")).toBeVisible();
  await button(page, "Approve").click();
  await expect(dialog(page)).toContainText("Approve this step for Anna");
  await expect(dialog(page)).toContainText("whoever decides after you");
  await dialog(page).getByRole("button", { name: "Approve" }).click();
  await expect(dialog(page)).toBeHidden();
  await expect(page.getByText("Step approved", { exact: true })).toBeVisible();
  // The portal hears which step it was, so that nobody decides about the next one by accident.
  expect(decisions).toEqual([{ step: 2, result: "approve" }]);
});

test("whoever decides for somebody reads why", async ({ page }) => {
  await pretend(page, {
    approvals: [
      { ...usual, inPlaceOf: person(42, "jane", "Jane Doe"), as: "deputy" },
    ],
  });
  await page.goto(`/approvals/${usual.id}`);
  await expect(
    page.getByText("You decide for Jane Doe, as a deputy."),
  ).toBeVisible();
  await expect(page.getByText("As an administrator")).toBeHidden();

  await page.unrouteAll();
  await pretend(page, {
    approvals: [
      { ...usual, inPlaceOf: person(42, "jane", "Jane Doe"), as: "owner" },
    ],
  });
  await page.reload();
  await expect(
    page.getByText("As the owner of the application you can decide instead"),
  ).toBeVisible();
});

test("somebody else was faster", async ({ page, problems }) => {
  problems.allow(/409/);
  await pretend(page);
  await page.goto(`/approvals/${id(1)}`);
  await page.route("**/api/v1/access-requests/*/decision", (route) =>
    route.fulfill({
      status: 409,
      contentType: "application/problem+json",
      json: { status: 409, title: "", code: "access.request_closed" },
    }),
  );
  await expect(button(page, "Approve")).toBeVisible();
  await page.unroute("**/api/v1/approvals");
  await page.route("**/api/v1/approvals", (route) =>
    route.fulfill({ json: { today, approvals: approvals.slice(1) } }),
  );
  await button(page, "Approve").click();
  await dialog(page).getByRole("button", { name: "Approve" }).click();
  await expect(dialog(page).getByRole("alert")).toContainText(
    "This request is closed already.",
  );
  await dialog(page).getByRole("button", { name: "Cancel" }).click();
  await expect(
    page.getByText("This request does not wait for you."),
  ).toBeVisible();
  await expect(title(page)).toBeFocused();
  await expect(rows(page)).toHaveCount(2);
});

test("the home page says what waits, what ends soon and what there is", async ({
  page,
}) => {
  await pretend(page);
  await page.goto("/");
  const section = (name: string) =>
    page.getByRole("region", { name }).getByRole("listitem");
  await expect(section("Waits for your decision")).toHaveCount(3);
  await expect(section("Ends soon")).toHaveText([
    /Archive.*Ends today/s,
    /Backup.*10 days left/s,
  ]);
  await expect(section("My access")).toHaveText([/Chat.*153 days left/s]);
  await section("Waits for your decision").first().getByRole("link").click();
  await expect(title(page)).toHaveText("Wiki: Reader");
});

test("many requests do not hide the rest of the home page", async ({
  page,
}) => {
  await pretend(page, {
    approvals: Array.from({ length: 120 }, (_, number) => ({
      ...usual,
      id: id(100 + number),
    })),
  });
  await page.goto("/");
  await expect(
    page
      .getByRole("region", { name: "Waits for your decision" })
      .getByRole("listitem"),
  ).toHaveCount(5);
  await expect(nav(page).getByText("99+")).toBeVisible();
  await page.getByRole("link", { name: "Show all (120)" }).click();
  await expect(rows(page)).toHaveCount(120);
});

test("without anything the pages say so", async ({ page }) => {
  await pretend(page, { approvals: [], assignments: [] });
  await page.goto("/");
  await expect(page.getByText("You have no access yet.")).toBeVisible();
  await expect(page.locator("main").getByRole("region")).toHaveCount(0);
  await nav(page).getByRole("link", { name: "Approvals", exact: true }).click();
  await expect(
    page.getByText("Nothing waits for your decision."),
  ).toBeVisible();
});

test("a critical role is approved only after a fresh sign-in", async ({
  page,
  problems,
}) => {
  problems.allow(/status of 403/);
  const asked: string[] = [];
  let fresh = false;
  await page.route("**/api/v1/sign-in?*", (route) => {
    asked.push(new URL(route.request().url()).searchParams.get("again") ?? "");
    fresh = true;
    return route.fulfill({ status: 303, headers: { Location: "/" } });
  });
  const decisions = await pretend(page);
  await page.route("**/api/v1/approvals", (route) =>
    route.fulfill({
      json: { today, approvals: [{ ...usual, signInAgain: !fresh }] },
    }),
  );
  await page.goto(`/approvals/${id(1)}`);
  await expect(page.getByText("This role is critical.")).toBeVisible();
  await expect(button(page, "Approve")).toHaveCount(0);
  await button(page, "Reject").click();
  await expect(dialog(page)).toBeVisible();
  await page.keyboard.press("Escape");
  await button(page, "Sign in again").click();

  // Back on the same page.
  await expect(button(page, "Approve")).toBeVisible();
  await expect(page).toHaveURL(`/approvals/${id(1)}`);
  await expect(page.getByText("This role is critical.")).toHaveCount(0);
  expect(asked).toEqual(["true"]);

  // The page was open for too long. The dialog says so, and leads there too.
  await page.route("**/api/v1/access-requests/*/decision", (route) =>
    route.fulfill({
      status: 403,
      contentType: "application/problem+json",
      json: { status: 403, title: "", code: "session.not_fresh" },
    }),
  );
  await button(page, "Approve").click();
  await dialog(page).getByRole("textbox").fill("For the audit");
  await dialog(page).getByRole("button", { name: "Approve" }).click();
  await expect(dialog(page).getByRole("alert")).toContainText(
    "You signed in more than 5 minutes ago",
  );
  await dialog(page).getByRole("button", { name: "Sign in again" }).click();
  await expect.poll(() => asked).toEqual(["true", "true"]);
  // What was typed is still there.
  await button(page, "Approve").click();
  await expect(dialog(page).getByRole("textbox")).toHaveValue("For the audit");
  expect(decisions).toEqual([]);
});

const views = {
  home: "/",
  list: "/approvals",
  detail: `/approvals/${id(1)}`,
  "only-reject": `/approvals/${id(2)}`,
  approve: `/approvals/${id(1)}`,
  reject: `/approvals/${id(1)}`,
  critical: `/approvals/${id(1)}`,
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
        await pretend(page, {
          ...(name === "critical" && {
            approvals: [{ ...usual, signInAgain: true }, ...approvals.slice(1)],
          }),
        });
        await page.goto(path);
        await expect(title(page)).toBeVisible();
        await expect(page.locator("main ul > li")).toHaveCount(
          // What excludes the role is a list too.
          { home: 6, "only-reject": 4 }[name] ?? 3,
        );
        if (name === "approve" || name === "reject") {
          await page
            .locator("main section button")
            .nth(name === "approve" ? 0 : 1)
            .click();
          await expect(dialog(page)).toBeVisible();
          if (name === "reject") {
            await dialog(page).locator("[type=submit]").click();
            await expect(page.locator("[aria-invalid=true]")).toHaveCount(1);
          }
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
              path: `${process.env["SHOTS"]}/approvals-${name}-${language}-${colorScheme}-${String(width)}.png`,
              fullPage: name !== "approve" && name !== "reject",
            });
          if (width === 1024 || width === 320) continue;
          const { violations } = await new AxeBuilder({ page }).analyze();
          expect(violations).toEqual([]);
        }
      });
  }
}
