<script setup lang="ts">
import USelectMenu from "@nuxt/ui/components/SelectMenu.vue";
import { computed, onScopeDispose, ref, watch } from "vue";

import { t } from "../../i18n";
import { type Manager, usePeople } from "./queries";

/** Chooses the manager of a person among all people. */
const { person } = defineProps<{
  /** The ID of the person, who cannot be chosen. */
  person: string;
}>();
const manager = defineModel<Manager | undefined>({ required: true });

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
const { data, isLoading, isPlaceholderData } = usePeople(() => search.value);
/** What is shown belongs to an earlier text. Whoever types fast and presses Enter must not choose from that. */
const behind = computed(
  () => typed.value.trim() !== search.value || isPlaceholderData.value,
);

interface Choice {
  id: string;
  label: string;
  description?: string;
}
const nobody = computed<Choice>(() => ({
  id: "nobody",
  label: t("people.manager.nobody"),
}));
const choiceOf = ({ id, displayName, username }: Manager): Choice => ({
  id,
  label: displayName,
  description: username,
});
const found = computed(
  () =>
    data.value?.pages
      .flatMap((page) => page.people)
      .filter(
        ({ id, status }) =>
          id !== person && (status === "active" || status === "invited"),
      ) ?? [],
);
const choices = computed(() =>
  behind.value
    ? []
    : [
        ...(typed.value.trim() ? [] : [nobody.value]),
        ...found.value.map(choiceOf),
      ],
);
const chosen = computed({
  get: () => (manager.value ? choiceOf(manager.value) : nobody.value),
  set: ({ id }) => {
    manager.value = found.value.find((one) => one.id === id);
  },
});
</script>

<template>
  <USelectMenu
    v-model="chosen"
    v-model:search-term="typed"
    :items="choices"
    by="id"
    :aria-label="t('people.manager.chosen', { name: chosen.label })"
    ignore-filter
    :loading="behind || isLoading"
    :search-input="{ placeholder: t('people.search') }"
    class="w-full"
  >
    <template #empty>{{
      behind || isLoading ? t("people.loading") : t("people.empty")
    }}</template>
  </USelectMenu>
</template>
