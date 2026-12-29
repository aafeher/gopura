import { defineStore } from "pinia";
import { computed, readonly, ref } from "vue";

import {
  browserLanguage,
  isLanguage,
  type Language,
  setLanguage,
} from "./i18n";
import { saveSettings, type Settings } from "./session";
import { remember, remembered } from "./storage";

export const themes = ["system", "dark", "light"] as const;
export type Theme = (typeof themes)[number];
export type LanguageChoice = Language | "browser";

const toTheme = (value: string | null): Theme =>
  value === "dark" || value === "light" ? value : "system";
const toLanguage = (value: string | null): LanguageChoice =>
  isLanguage(value) ? value : "browser";

/**
 * Personal settings. The portal stores the theme and the language with the person. The browser remembers them too, for the
 * first moment and for the pages of the sign-in.
 */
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

  /** Chosen in this tab, but not stored with the person yet. */
  const unsaved = ref<Settings>({});
  const failed = ref(false);
  const saveFailed = computed(
    () => failed.value && Object.keys(unsaved.value).length > 0,
  );
  let saving = false;

  /** One after the other, so that the last choice wins. After a failure the next choice takes the earlier one along. */
  async function save(chosen: Settings): Promise<void> {
    unsaved.value = { ...unsaved.value, ...chosen };
    if (saving) return;
    saving = true;
    failed.value = false;
    while (!failed.value && Object.keys(unsaved.value).length > 0) {
      const sent = unsaved.value;
      if (await saveSettings(sent)) {
        // What was chosen in the meantime is still to be sent.
        if (unsaved.value.theme === sent.theme) forget("theme");
        if (unsaved.value.language === sent.language) forget("language");
      } else failed.value = true;
    }
    saving = false;
  }

  function forget(setting: keyof Settings): void {
    unsaved.value = Object.fromEntries(
      Object.entries(unsaved.value).filter(([name]) => name !== setting),
    );
  }

  /**
   * Takes over what the person has chosen, perhaps on another device. Without a choice the one of this browser stays, and
   * so does a choice that could not be stored. It is not sent again here, because it may be older than the stored one.
   */
  function adopt(stored: Settings): void {
    if (saving) return;
    if (stored.theme && !unsaved.value.theme && stored.theme !== theme.value)
      showTheme(stored.theme);
    const chosen = stored.language && toLanguage(stored.language);
    if (chosen && !unsaved.value.language && chosen !== language.value)
      void showLanguage(chosen);
  }

  function setTheme(value: Theme): void {
    showTheme(value);
    void save({ theme: value });
  }

  function showTheme(value: Theme): void {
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

  async function showLanguage(value: LanguageChoice): Promise<boolean> {
    const applied = await applyLanguage(value);
    if (applied) remember("language", value === "browser" ? null : value);
    return applied;
  }

  async function chooseLanguage(value: LanguageChoice): Promise<void> {
    if (await showLanguage(value)) await save({ language: value });
  }

  function setSingleKeys(value: boolean): void {
    singleKeys.value = value;
    remember("single-keys", value ? null : "off");
  }

  // Another tab changed something, and that is newer than what this one could not store. After clear() the key is null.
  addEventListener("storage", ({ key }) => {
    if (key === null || key === "theme") {
      forget("theme");
      theme.value = toTheme(remembered("theme"));
    }
    if (key === null || key === "single-keys")
      singleKeys.value = remembered("single-keys") !== "off";
    if (key === null || key === "language") {
      forget("language");
      // Not stored again: the other tab may have moved on.
      void applyLanguage(toLanguage(remembered("language")));
    }
  });

  return {
    theme: readonly(theme),
    language: readonly(language),
    languageFailed: readonly(languageFailed),
    singleKeys: readonly(singleKeys),
    saveFailed,
    isDark,
    adopt,
    setTheme,
    chooseLanguage,
    setSingleKeys,
  };
});
