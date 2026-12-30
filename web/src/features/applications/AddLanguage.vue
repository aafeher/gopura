<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UDropdownMenu from "@nuxt/ui/components/DropdownMenu.vue";
import { computed, nextTick } from "vue";

import { languageNames, t } from "../../i18n";

/** Adds a language to the texts of the form around it. */
const { languages } = defineProps<{ languages: string[] }>();
const added = defineModel<string[]>({ required: true });

const items = computed(() =>
  languageNames
    .filter(([tag]) => !languages.includes(tag))
    .map(([tag, label]) => ({
      label,
      lang: tag,
      onSelect: () => {
        chosen = tag;
      },
    })),
);

// Runs when the menu has closed. The first new field gets the focus: the button may be gone.
let chosen = "";
function closed(event: Event): void {
  if (!chosen) return;
  event.preventDefault();
  const tag = chosen;
  chosen = "";
  added.value = [...added.value, tag];
  void nextTick(() => {
    document.querySelector<HTMLElement>(`form [data-name="${tag}"]`)?.focus();
  });
}
</script>

<template>
  <UDropdownMenu
    v-if="items.length > 0"
    :items="items"
    :content="{ align: 'start', onCloseAutoFocus: closed }"
    :modal="false"
  >
    <UButton color="neutral" variant="outline" icon="i-lucide-languages">{{
      t("applications.form.addLanguage")
    }}</UButton>
  </UDropdownMenu>
</template>
