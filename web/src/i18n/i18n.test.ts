import { afterEach, beforeEach, expect, test, vi } from "vitest";

import { chooseLanguage } from "./choose";
import {
  formatDay,
  formatList,
  formatNumber,
  formatTime,
  textOrder,
} from "./format";
import {
  errorText,
  i18n,
  type Keys,
  language,
  libraryLocale,
  plural,
  type PluralKey,
  setLanguage,
  startLanguage,
  t,
  textOf,
  textsIn,
} from "./index";

const page = {
  documentElement: { lang: "", dataset: {} as Record<string, string> },
};

beforeEach(async () => {
  vi.stubGlobal("document", page);
  await setLanguage("en");
});
afterEach(() => {
  vi.unstubAllGlobals();
  vi.doUnmock("./languages/hu");
  vi.resetModules();
});

test.each([
  [["hu"], "hu"],
  [["hu-HU"], "hu"],
  [["de-AT", "hu-HU", "en"], "hu"],
  [[null, "en-GB", "hu"], "en"],
  [["de"], "en"],
  [["", "not a tag", "constructor"], "en"],
  [[], "en"],
])("the wishes %j give %s", (wishes, expected) => {
  expect(chooseLanguage(wishes, ["en", "hu"])).toBe(expected);
});

test("a language with a region is preferred if there is one", () => {
  expect(chooseLanguage(["pt-BR"], ["pt", "pt-BR"])).toBe("pt-BR");
  expect(chooseLanguage(["pt-PT"], ["pt", "pt-BR"])).toBe("pt");
});

test("the language changes everywhere", async () => {
  const english = t("access.empty");
  await setLanguage("hu");
  expect(t("access.empty")).not.toBe(english);
  expect(libraryLocale.value.code).toBe("hu");
  expect(page.documentElement.lang).toBe("hu");
});

test("a text of an administrator falls back to the language of the installation", async () => {
  page.documentElement.dataset["defaultLanguage"] = "hu";
  expect(textOf({ hu: "Tudástár", en: "Wiki" })).toBe("Wiki");
  expect(textOf({ de: "Wissen", hu: "Tudástár" })).toBe("Tudástár");
  // The default language was another one when the text was entered.
  expect(textOf({ de: "Wissen" })).toBe("Wissen");
  expect(textOf({})).toBe("");
  await setLanguage("hu");
  expect(textOf({ hu: "Tudástár", en: "Wiki" })).toBe("Tudástár");
  delete page.documentElement.dataset["defaultLanguage"];
});

test("the choice of the person comes before the browser", async () => {
  vi.stubGlobal("navigator", { languages: ["en"] });
  vi.stubGlobal("localStorage", { getItem: () => "hu" });
  await startLanguage();
  expect(language()).toBe("hu");
});

test("without storage the browser decides", async () => {
  vi.stubGlobal("navigator", { languages: ["hu-HU"] });
  vi.stubGlobal("localStorage", undefined);
  await startLanguage();
  expect(language()).toBe("hu");
});

test("the installation decides if the browser asks for no language that exists", async () => {
  vi.stubGlobal("localStorage", undefined);
  page.documentElement.dataset["defaultLanguage"] = "hu";
  vi.stubGlobal("navigator", { languages: ["de"] });
  await startLanguage();
  expect(language()).toBe("hu");
  vi.stubGlobal("navigator", { languages: ["de", "en-GB"] });
  await startLanguage();
  expect(language()).toBe("en");
  delete page.documentElement.dataset["defaultLanguage"];
});

test("if a language cannot be loaded, the page is in English", async () => {
  vi.stubGlobal("navigator", { languages: ["hu"] });
  vi.resetModules();
  vi.doMock("./languages/hu", () => {
    throw new Error("no connection");
  });
  const fresh = await import("./index");
  await fresh.startLanguage();
  expect(fresh.language()).toBe("en");
  expect(fresh.t("access.empty")).toMatch(/access/);
});

test("a language that does not arrive does not keep the page empty", async () => {
  vi.useFakeTimers();
  try {
    vi.stubGlobal("navigator", { languages: ["hu"] });
    vi.resetModules();
    vi.doMock("./languages/hu", () => new Promise(() => undefined));
    const fresh = await import("./index");
    const started = fresh.startLanguage();
    await vi.advanceTimersByTimeAsync(3000);
    await started;
    expect(fresh.language()).toBe("en");
  } finally {
    vi.useRealTimers();
  }
});

test("the last choice wins, also if an earlier one arrives later", async () => {
  const both = [setLanguage("hu"), setLanguage("en")];
  expect(await Promise.all(both)).toEqual([false, true]);
  expect(language()).toBe("en");
});

test("a forgotten value is reported during development", () => {
  const report = vi.spyOn(console, "error").mockReturnValue(undefined);
  i18n.global.mergeLocaleMessage("en", { hello: "Hello {name}" });
  t("hello" as "access.empty");
  expect(report).toHaveBeenCalledWith("hello needs a value for {name}");
  report.mockClear();
  t("hello" as "access.empty", { name: "Ada" });
  expect(report).not.toHaveBeenCalled();
  report.mockRestore();
});

test("the types know a plural from a list with an entry called other", () => {
  interface Texts {
    days: { one: string; other: string };
    reasons: { other: string; vacation: string };
  }
  const plurals: Record<Keys<Texts, "plural">, true> = { days: true };
  const texts: Record<Keys<Texts, "text">, true> = {
    "reasons.other": true,
    "reasons.vacation": true,
  };
  expect([plurals, texts]).toHaveLength(2);
});

test("a missing text falls back to English", async () => {
  await setLanguage("hu");
  i18n.global.mergeLocaleMessage("en", { onlyEnglish: "Hello {name}" });
  expect(t("onlyEnglish" as "access.empty", { name: "Ada" })).toBe("Hello Ada");
});

test("plurals follow the language, not the rule of English", () => {
  const key = "days" as PluralKey;
  i18n.global.mergeLocaleMessage("en", {
    days: { one: "{count} day", other: "{count} days" },
  });
  i18n.global.setLocaleMessage("pl", {
    days: { one: "{count} dzień", few: "{count} dni", many: "{count} dni." },
  });
  const show = (counts: number[]) => counts.map((n) => plural(key, n));
  expect(show([0, 1, 1200])).toEqual(["0 days", "1 day", "1,200 days"]);
  i18n.global.locale.value = "pl";
  expect(show([1, 2, 5, 22])).toEqual(["1 dzień", "2 dni", "5 dni.", "22 dni"]);
  // Polish has a form for fractions that is missing here.
  expect(show([1.5])).toEqual(["1.5 days"]);
});

test("an error that this page does not know yet has a text too", () => {
  expect(errorText({ code: "session.missing" })).toMatch(/sign in/i);
  const unknown = { code: "from.the_future" as "server.failed" };
  expect(errorText(unknown)).toBe(errorText({ code: "server.failed" }));
});

test("dates, numbers, lists and the order follow the language", async () => {
  const names = [
    "Zoltán",
    "Ödön",
    "Olga",
    "Áron",
    "Csaba",
    "Cili 10",
    "Cili 2",
  ];
  expect(formatDay("2027-03-05")).toBe("Mar 5, 2027");
  expect(formatNumber(12345.5)).toBe("12,345.5");
  expect(formatList(["a", "b", "c"])).toBe("a, b, and c");
  await setLanguage("hu");
  expect(formatDay("2027-03-05")).toBe("2027. márc. 5.");
  expect(formatNumber(12345.5)).toBe("12\u00a0345,5");
  expect(formatList(["a", "b", "c"])).toBe("a, b és c");
  expect(names.sort(textOrder())).toEqual([
    "Áron",
    "Cili 2",
    "Cili 10",
    "Csaba",
    "Olga",
    "Ödön",
    "Zoltán",
  ]);
});

test("a time moves with the time zone, a day does not", () => {
  const before = process.env.TZ;
  try {
    process.env.TZ = "America/Los_Angeles";
    expect(formatTime("2027-03-05T02:30:00Z")).toMatch(
      /^Mar 4, 2027, 6:30\sPM$/,
    );
    expect(formatDay("2027-03-05")).toBe("Mar 5, 2027");
  } finally {
    process.env.TZ = before;
    if (before === undefined) delete process.env.TZ;
  }
});

test("a text in several languages leaves out those that do not have it", async () => {
  vi.doMock("./languages/hu", () => ({
    default: { texts: { confirm: { cancel: "Mégse" } } },
  }));
  const texts = await textsIn(["en", "hu", "pl"]);
  expect(texts("confirm.cancel")).toEqual({ en: "Cancel", hu: "Mégse" });
  expect(texts("list.again")).toEqual({ en: t("list.again") });
});
