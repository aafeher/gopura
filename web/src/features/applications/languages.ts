import { computed, ref } from "vue";

import { defaultLanguage } from "../../i18n";

/** The languages of a form: the one that every text needs, those that have a text already, and those that are added. */
export function useLanguages(texts: () => Record<string, string>[]) {
  const added = ref<string[]>([]);
  return {
    added,
    languages: computed(() => [
      ...new Set([
        defaultLanguage(),
        ...texts().flatMap((one) => Object.keys(one)),
        ...added.value,
      ]),
    ]),
  };
}
