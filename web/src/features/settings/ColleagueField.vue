<script setup lang="ts">
import USelectMenu from "@nuxt/ui/components/SelectMenu.vue";
import { computed, onScopeDispose, ref, watch } from "vue";

import { failureText, t } from "../../i18n";
import { type Colleague, shortestSearch, useColleagues } from "./queries";

/** Chooses one of the people who are here. Nobody can leaf through all of them, so it begins with a search. */
const person = defineModel<Colleague | undefined>({ required: true });

const typed = ref("");
const search = ref("");
let waiting: ReturnType<typeof setTimeout> | undefined;
watch(typed, (value) => {
  clearTimeout(waiting);
  waiting = setTimeout(() => (search.value = value.trim()), 250);
});
onScopeDispose(() => {
  clearTimeout(waiting);
});
const { data, error, isLoading } = useColleagues(() => search.value);
const short = computed(() => typed.value.trim().length < shortestSearch);
/** What is shown belongs to an earlier text. Whoever types fast and presses Enter must not choose from that. */
const behind = computed(() => typed.value.trim() !== search.value);

interface Choice {
  id: string;
  label: string;
  description: string;
}
const choiceOf = ({ id, displayName, username }: Colleague): Choice => ({
  id,
  label: displayName,
  description: username,
});
const found = computed(() =>
  short.value || behind.value ? [] : (data.value?.people ?? []),
);
const chosen = computed({
  get: () => person.value && choiceOf(person.value),
  set: (choice) => {
    // Not from what was found: the field clears the search before it tells the choice.
    person.value = choice && {
      id: choice.id,
      displayName: choice.label,
      username: choice.description,
    };
  },
});
const empty = computed(() => {
  if (short.value) return t("settings.deputy.search");
  if (behind.value || isLoading.value) return t("list.loading");
  return error.value ? failureText(error.value) : t("settings.deputy.empty");
});
</script>

<template>
  <USelectMenu
    v-model="chosen"
    v-model:search-term="typed"
    :items="found.map(choiceOf)"
    by="id"
    :placeholder="t('settings.deputy.nobody')"
    :aria-label="
      t('settings.deputy.chosen', {
        name: person?.displayName ?? t('settings.deputy.nobody'),
      })
    "
    ignore-filter
    :loading="!short && (behind || isLoading)"
    :search-input="{ placeholder: t('settings.deputy.search') }"
    class="w-full"
  >
    <template #empty>{{ empty }}</template>
  </USelectMenu>
</template>
