import { defineStore } from "pinia";
import { computed, readonly, ref } from "vue";

import {
  browserLanguage,
  isLanguage,
  type Language,
  setLanguage,
} from "./i18n";
import { remember, remembered } from "./storage";

export const themes = ["system", "dark", "light"] as const;
export type Theme = (typeof themes)[number];
export type LanguageChoice = Language | "browser";

const toTheme = (value: string | null): Theme =>
  value === "dark" || value === "light" ? value : "system";
const toLanguage = (value: string | null): LanguageChoice =>
  isLanguage(value) ? value : "browser";

/** Personal settings. The browser remembers them, because nobody is signed in yet. */
export const usePreferences = defineStore("preferences", () => {
  const theme = ref(toTheme(remembered("theme")));
  const language = ref(toLanguage(remembered("language")));
  const languageFailed = ref(false);
  const singleKeys = ref(remembered("single-keys") !== "off");

  const system = matchMedia("(prefers-color-scheme: dark)");
  const systemIsDark = ref(system.matches);
  system.addEventListener("change", ({ matches }) => {
    systemIsDark.value = matches;
  });
  const isDark = computed(() =>
    theme.value === "system" ? systemIsDark.value : theme.value === "dark",
  );

  function setTheme(value: Theme): void {
    theme.value = value;
    remember("theme", value === "system" ? null : value);
    // public/theme.js owns the classes, because it runs before the application.
    dispatchEvent(new CustomEvent("gopura:theme", { detail: value }));
  }

  /** Returns whether the language changed. If it cannot be loaded, the old one stays. */
  async function applyLanguage(value: LanguageChoice): Promise<boolean> {
    languageFailed.value = false;
    try {
      const applied = await setLanguage(
        value === "browser" ? browserLanguage() : value,
      );
      if (applied) language.value = value;
      return applied;
    } catch {
      languageFailed.value = true;
      return false;
    }
  }

  async function chooseLanguage(value: LanguageChoice): Promise<void> {
    if (await applyLanguage(value))
      remember("language", value === "browser" ? null : value);
  }

  function setSingleKeys(value: boolean): void {
    singleKeys.value = value;
    remember("single-keys", value ? null : "off");
  }

  // Another tab changed something. After clear() the key is null.
  addEventListener("storage", ({ key }) => {
    if (key === null || key === "theme")
      theme.value = toTheme(remembered("theme"));
    if (key === null || key === "single-keys")
      singleKeys.value = remembered("single-keys") !== "off";
    if (key === null || key === "language")
      // Not stored again: the other tab may have moved on.
      void applyLanguage(toLanguage(remembered("language")));
  });

  return {
    theme: readonly(theme),
    language: readonly(language),
    languageFailed: readonly(languageFailed),
    singleKeys: readonly(singleKeys),
    isDark,
    setTheme,
    chooseLanguage,
    setSingleKeys,
  };
});
