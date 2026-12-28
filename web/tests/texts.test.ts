import { expect, test } from "vitest";

import {
  checkSignInTexts,
  checkTexts,
  type Input,
} from "../scripts/check-texts";

const good = (): Input => ({
  locales: {
    en: {
      "ui.json": {
        home: { hello: "Hello {name}" },
        bye: "Bye",
        days: { one: "One day", other: "{count} days" },
      },
      "errors.json": { server: { failed: "Try again." } },
    },
    hu: {
      "ui.json": {
        home: { hello: "Szia {name}" },
        bye: "Viszlát",
        days: { one: "Egy nap", other: "{count} nap" },
      },
      "errors.json": { server: { failed: "Próbáld újra." } },
    },
  },
  offered: ["hu", "en"],
  codes: ["server.failed"],
  source: `t("home.hello"); t("bye"); plural('days', 2)`,
});

test("a list with an entry called other is not a plural", () => {
  const input = good();
  for (const files of Object.values(input.locales))
    Object.assign(files["ui.json"] as object, {
      reasons: { other: "Other", vacation: "Vacation" },
    });
  input.source += `t("reasons.other"); t("reasons.vacation")`;
  expect(checkTexts(input)).toEqual([]);
});

test("complete texts are accepted", () => {
  expect(checkTexts(good())).toEqual([]);
});

const ui = (language: string, content: object) => (input: Input) => {
  Object.assign(input.locales[language]?.["ui.json"] as object, content);
};
const hello = (text: unknown) => ui("hu", { home: { hello: text } });

test.each<[string, (input: Input) => void, string]>([
  [
    "a lost placeholder in a form",
    (i) => {
      for (const [language, one] of [
        ["en", "{name} has {count} day"],
        ["hu", "Egy nap"],
      ] as const)
        ui(language, { days: { one, other: "{name}: {count}" } })(i);
    },
    'hu/ui.json: days has no {name} in the form "one"',
  ],
  [
    "a missing text",
    ui("hu", { home: {} }),
    "hu/ui.json: home.hello is missing",
  ],
  [
    "a text only in a translation",
    ui("hu", { more: "Több" }),
    "hu/ui.json: more does not exist in English",
  ],
  [
    "a missing file",
    (i) => delete i.locales.hu?.["errors.json"],
    "hu/errors.json: server.failed is missing",
  ],
  ["an empty text", ui("hu", { bye: " " }), "hu/ui.json: bye is empty"],
  ["a number", ui("hu", { bye: 5 }), "hu/ui.json: bye is empty"],
  [
    "a space at the end",
    hello("Szia {name} "),
    "hu/ui.json: home.hello starts or ends with a space",
  ],
  [
    "the plural syntax of the library",
    hello("Szia {name} | Sziasztok"),
    'hu/ui.json: home.hello contains "|" or "@"',
  ],
  [
    "a broken placeholder",
    hello("Szia {name} {"),
    "hu/ui.json: home.hello contains a brace that is not part of a {name}",
  ],
  ["HTML", hello("<b>Szia</b> {name}"), "hu/ui.json: home.hello contains HTML"],
  [
    "another placeholder",
    hello("Szia {name} {nev}"),
    "hu/ui.json: home.hello has the unknown placeholder {nev}",
  ],
  [
    "another placeholder in a form",
    ui("hu", { days: { one: "{nap} nap", other: "{count} nap" } }),
    'hu/ui.json: days has the unknown placeholder {nap} in the form "one"',
  ],
  [
    "a missing form",
    ui("hu", { days: { other: "{count} nap" } }),
    'hu/ui.json: days has no form "one"',
  ],
  [
    "a form of another language",
    ui("hu", {
      days: { one: "Egy nap", few: "Pár nap", other: "{count} nap" },
    }),
    'hu/ui.json: days has the form "few", which is never used',
  ],
  [
    "a plural in one language only",
    ui("hu", { days: "nap" }),
    "hu/ui.json: days depends on a number in one language only",
  ],
  [
    "an unused text",
    (i) => (i.source = "t('bye'); plural('days', 2)"),
    "en/ui.json: home.hello is not used",
  ],
  [
    "an error without a text",
    (i) => i.codes.push("session.missing"),
    "en/errors.json: session.missing is missing",
  ],
  [
    "a text without an error",
    (i) => (i.codes = []),
    "en/errors.json: server.failed is not an error of the API",
  ],
  [
    "a language that is not offered",
    (i) => (i.offered = ["en"]),
    "locales/ has en, hu, but the interface offers en",
  ],
])("%s is reported", (_, change, expected) => {
  const input = good();
  change(input);
  expect(checkTexts(input)).toEqual([expected]);
});

const english = "# Comment\n\nhello=It''s {0}\nbye=Bye\n";

test("a language of the sign-in pages may have more texts than English", () => {
  const hu = "hello=Ez {0}\nbye=Viszlát\nmore=Még\n";
  expect(checkSignInTexts({ en: english, hu })).toEqual([]);
});

test.each([
  ["a missing text", "hello=Ez {0}", "hu: bye is missing"],
  ["a lost placeholder", "hello=Ez\nbye=Á", "hu: hello has other placeholders"],
  ["an empty text", "hello=Ez {0}\nbye=", "hu: bye is empty"],
  ["a repeated text", "hello={0}\nbye=Á\nbye=B", "hu: bye is there twice"],
  [
    "a single quote",
    "hello={0}\nbye=l'été",
    "hu: bye has a single quote, write two",
  ],
  ["the engine", "hello={0}\nbye=Keycloak", "hu: bye names the engine"],
  ["a broken line", "hello={0}\nbye=Á\nbroken", 'hu: "broken" is not a text'],
])("%s in the sign-in pages is reported", (_, hu, expected) => {
  expect(checkSignInTexts({ en: english, hu })).toEqual([expected]);
});
