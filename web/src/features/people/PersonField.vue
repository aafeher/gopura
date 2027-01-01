<script setup lang="ts">
import USelectMenu from "@nuxt/ui/components/SelectMenu.vue";
import { computed, onScopeDispose, ref, watch } from "vue";

import { t } from "../../i18n";
import { type Manager, usePeople } from "./queries";

/** Chooses one of all people who are here, or nobody. */
const { except, nobody, label } = defineProps<{
  /** The ID of somebody who cannot be chosen. */
  except?: string;
  /** The text for nobody. */
  nobody: string;
  /** Says who is chosen, and for what. */
  label: (name: string) => string;
}>();
const person = defineModel<Manager | undefined>({ required: true });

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
const none = computed<Choice>(() => ({ id: "nobody", label: nobody }));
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
        ({ id, status, lastDay }) =>
          id !== except &&
          !lastDay &&
          (status === "active" || status === "invited"),
      ) ?? [],
);
const choices = computed(() =>
  behind.value
    ? []
    : [
        ...(typed.value.trim() ? [] : [none.value]),
        ...found.value.map(choiceOf),
      ],
);
const chosen = computed({
  get: () => (person.value ? choiceOf(person.value) : none.value),
  set: ({ id }) => {
    person.value = found.value.find((one) => one.id === id);
  },
});
</script>

<template>
  <USelectMenu
    v-model="chosen"
    v-model:search-term="typed"
    :items="choices"
    by="id"
    :aria-label="label(chosen.label)"
    ignore-filter
    :loading="behind || isLoading"
    :search-input="{ placeholder: t('people.search') }"
    class="w-full"
  >
    <template #empty>{{
      behind || isLoading ? t("list.loading") : t("people.empty")
    }}</template>
  </USelectMenu>
</template>
