import { shallowRef } from "vue";
import { createI18n, type I18nOptions } from "vue-i18n";

import type { Problem } from "../api/client";
import { chooseLanguage } from "./choose";
import en from "./languages/en";

// English is always loaded, because missing texts fall back to it. The others are loaded when they are needed.
const languages = {
  en: () => Promise.resolve({ default: en }),
  hu: () => import("./languages/hu"),
};
export type Language = keyof typeof languages;

type Texts = typeof en.texts;
type Category = Intl.LDMLPluralRule;
// The same rule as in scripts/check-texts.ts: "other", and only names of categories.
type Kind<T> = T extends string
  ? "text"
  : T extends { other: string }
    ? [keyof T] extends [Category]
      ? "plural"
      : "group"
    : "group";
/** The keys of all texts, or of all plurals. */
export type Keys<
  T,
  Wanted extends "text" | "plural",
  Path extends string = "",
> = {
  [K in keyof T & string]: Kind<T[K]> extends Wanted
    ? `${Path}${K}`
    : Kind<T[K]> extends "group"
      ? Keys<T[K], Wanted, `${Path}${K}.`>
      : never;
}[keyof T & string];
export type TextKey = Keys<Texts, "text">;
export type PluralKey = Keys<Texts, "plural">;
type Values = Record<string, string>;

// With a wide type, because the other languages are added later.
const messages: NonNullable<I18nOptions["messages"]> = { en: en.texts };

/** For main.ts and tests. Everything else uses the functions below. */
export const i18n = createI18n({
  legacy: false,
  locale: "en",
  fallbackLocale: "en",
  messages,
});
const { locale } = i18n.global;

/** The texts of the component library in the current language. */
export const libraryLocale = shallowRef<
  Omit<typeof en.library, "code"> & { code: string }
>(en.library);

/** The current language, as a tag for Intl. */
export const language = (): string => locale.value;

/** A text in the current language. The key must be complete in the source, so that unused texts are found. */
export function t(key: TextKey, values: Values = {}): string {
  if (import.meta.env.DEV) {
    for (const [, name = ""] of String(i18n.global.tm(key)).matchAll(
      /\{(\w+)\}/g,
    ))
      if (!(name in values))
        console.error(`${key} needs a value for {${name}}`);
  }
  return i18n.global.t(key, values);
}

/** A text that depends on a number. It can contain {count}. */
export function plural(
  key: PluralKey,
  count: number,
  values: Values = {},
): string {
  const path: string = key;
  const form = (tag: string) =>
    `${path}.${new Intl.PluralRules(tag).select(count)}`;
  // English has other forms, so the fallback needs a form of its own.
  const tag = i18n.global.te(form(language()), language()) ? language() : "en";
  const shown = new Intl.NumberFormat(tag).format(count);
  return i18n.global.t(form(tag), { ...values, count: shown }, { locale: tag });
}

/** What to tell a person about a failed request. */
export function errorText({ code }: Pick<Problem, "code">): string {
  const key = `errors.${code}` as const;
  // A page that is older than the portal does not know its newest codes.
  return t(i18n.global.te(key, "en") ? key : "errors.server.failed");
}

let wanted: Language = "en";

export async function setLanguage(tag: Language): Promise<void> {
  wanted = tag;
  const { default: loaded } = await languages[tag]();
  // Another language was chosen while this one was loading.
  if (wanted !== tag) return;
  i18n.global.setLocaleMessage(tag, loaded.texts);
  libraryLocale.value = loaded.library;
  locale.value = tag;
  document.documentElement.lang = tag;
}

/** Sets the language before the first text appears: the choice of the person, then the languages of the browser. */
export async function startLanguage(): Promise<void> {
  let chosen: string | null = null;
  try {
    chosen = localStorage.getItem("language");
  } catch {
    // The browser forbids storage. Its languages decide.
  }
  const available = Object.keys(languages) as Language[];
  try {
    // After three seconds the page appears in English, and changes when the language arrives.
    await Promise.race([
      setLanguage(chooseLanguage([chosen, ...navigator.languages], available)),
      new Promise((resolve) => setTimeout(resolve, 3000)),
    ]);
  } catch {
    // The file could not be loaded. A page in English is better than none.
  }
}
