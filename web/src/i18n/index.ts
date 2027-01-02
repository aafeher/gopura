import { shallowRef } from "vue";
import { createI18n, type I18nOptions } from "vue-i18n";

import { type Problem, RequestFailed } from "../api/client";
import { remembered } from "../storage";
import { chooseLanguage } from "./choose";
import en from "./languages/en";

// English is always loaded, because missing texts fall back to it. The others are loaded when they are needed.
const languages = {
  en: { name: "English", load: () => Promise.resolve({ default: en }) },
  hu: { name: "Magyar", load: () => import("./languages/hu") },
};
export type Language = keyof typeof languages;
const tags = Object.keys(languages) as Language[];
/** Every language with the name it has for its own speakers. */
export const languageNames = tags.map(
  (tag) => [tag, languages[tag].name] as const,
);
export const isLanguage = (value: string | null): value is Language =>
  tags.includes(value as Language);
/** The best language for this browser, or the one of the installation. The portal writes that into the page. */
export const browserLanguage = (): Language =>
  chooseLanguage([...navigator.languages, defaultLanguage()], tags);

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

/** The language of the installation. The portal writes it into the page. */
export const defaultLanguage = (): string =>
  document.documentElement.dataset["defaultLanguage"] ?? "en";

/**
 * A text that an administrator has entered in several languages, such as the name of an application. A missing one falls
 * back to the default language of the installation, which every text has. Without any text it is empty.
 */
export function textOf(texts: Record<string, string>): string {
  return (
    texts[language()] ??
    texts[defaultLanguage()] ??
    Object.values(texts)[0] ??
    ""
  );
}

/**
 * Loads these languages, and returns what gives a text in each of them, for texts that an administrator can change
 * afterwards. A language without this text is left out.
 */
export async function textsIn(
  wanted: string[],
): Promise<(key: TextKey) => Record<string, string>> {
  const loaded = await Promise.all(
    wanted
      .filter(isLanguage)
      .map(
        async (tag) =>
          [
            tag,
            (await languages[tag].load()).default.texts as unknown,
          ] as const,
      ),
  );
  return (key) =>
    Object.fromEntries(
      loaded.flatMap(([tag, texts]) => {
        let found = texts;
        for (const part of key.split("."))
          found = (found as Record<string, unknown> | undefined)?.[part];
        return typeof found === "string" ? [[tag, found]] : [];
      }),
    );
}

/** Whether there is a text with this key. */
export const hasText = (key: string): key is TextKey =>
  i18n.global.te(key, "en");

/** What to tell a person about a failed request. */
export function errorText({ code }: Pick<Problem, "code">): string {
  const key = `errors.${code}` as const;
  // A page that is older than the portal does not know its newest codes.
  return t(i18n.global.te(key, "en") ? key : "errors.server.failed");
}

/** What to tell a person about something that a call has thrown. */
export function failureText(failure: unknown): string {
  return failure instanceof RequestFailed
    ? errorText(failure.problem)
    : t("connection.failed");
}

let choices = 0;

/**
 * Returns false if another language was chosen while this one was loading. Then nothing changes, also after a failure.
 * Rejects if the language cannot be loaded.
 */
export async function setLanguage(tag: Language): Promise<boolean> {
  const mine = ++choices;
  try {
    const { default: loaded } = await languages[tag].load();
    if (mine !== choices) return false;
    i18n.global.setLocaleMessage(tag, loaded.texts);
    libraryLocale.value = loaded.library;
    locale.value = tag;
    document.documentElement.lang = tag;
    return true;
  } catch (error) {
    if (mine !== choices) return false;
    throw error;
  }
}

/** Sets the language before the first text appears: the choice of the person, then the languages of the browser. */
export async function startLanguage(): Promise<void> {
  const stored = remembered("language");
  const chosen = isLanguage(stored) ? stored : browserLanguage();
  try {
    // After three seconds the page appears in English, and changes when the language arrives.
    await Promise.race([
      setLanguage(chosen),
      new Promise((resolve) => setTimeout(resolve, 3000)),
    ]);
  } catch {
    // The file could not be loaded. A page in English is better than none.
  }
}
