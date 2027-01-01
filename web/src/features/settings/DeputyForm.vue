<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import { computed, nextTick, reactive, ref } from "vue";

import { RequestFailed } from "../../api/client";
import { failureText, t } from "../../i18n";
import { formatDay } from "../../i18n/format";
import { focusMistake, useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import ColleagueField from "./ColleagueField.vue";
import { type Colleague, useChooseDeputy } from "./queries";

const { today, latestDay } = defineProps<{
  today: string;
  latestDay: string;
}>();
const emit = defineEmits<{ chosen: [] }>();

const {
  mutateAsync: choose,
  isLoading: saving,
  error,
  reset,
} = useChooseDeputy();
const form = ref<HTMLFormElement>();
const wanted = reactive<{
  person: Colleague | undefined;
  firstDay: string;
  lastDay: string;
}>({ person: undefined, firstDay: today, lastDay: "" });
const body = () => ({
  deputyId: wanted.person?.id ?? "",
  firstDay: wanted.firstDay,
  lastDay: wanted.lastDay,
});
const { changed } = useChanges(body);
const submission = useSubmission(form, changed);

const mistakes = ref<string[]>([]);
const wrong = computed(
  () =>
    new Set([
      ...mistakes.value,
      ...(error.value instanceof RequestFailed
        ? (error.value.problem.errors ?? [])
        : []
      ).map(({ location }) => location.replace(/^body\./, "")),
    ]),
);
const general = computed(() =>
  error.value && wrong.value.size === 0 ? failureText(error.value) : "",
);
/** The last day cannot be before the first one. Days of the calendar are in order as texts too. */
const earliestEnd = computed(() =>
  wanted.firstDay > today && wanted.firstDay <= latestDay
    ? wanted.firstDay
    : today,
);
const within = (day: string, first: string) => day >= first && day <= latestDay;

async function submit(): Promise<void> {
  if (saving.value) return;
  reset();
  const { deputyId, firstDay, lastDay } = body();
  mistakes.value = [
    ...(deputyId ? [] : ["deputyId"]),
    ...(within(firstDay, today) ? [] : ["firstDay"]),
    ...(within(lastDay, earliestEnd.value) ? [] : ["lastDay"]),
  ];
  if (mistakes.value.length > 0) {
    await nextTick();
    focusMistake(form.value);
    return;
  }
  await submission(
    () => choose(body()),
    () => {
      emit("chosen");
    },
    () => t("settings.deputy.failed"),
  );
}
</script>

<template>
  <form
    ref="form"
    class="mt-4 grid gap-4 rail:grid-cols-2"
    novalidate
    autocomplete="off"
    @submit.prevent="submit"
  >
    <UFormField
      name="deputyId"
      :label="t('settings.deputy.person')"
      :help="t('settings.deputy.personHelp')"
      :error="wrong.has('deputyId') && t('settings.deputy.personMissing')"
      class="rail:col-span-2"
    >
      <ColleagueField v-model="wanted.person" />
    </UFormField>
    <UFormField
      name="firstDay"
      :label="t('settings.deputy.firstDay')"
      :error="
        wrong.has('firstDay') &&
        t('request.lastDayInvalid', {
          first: formatDay(today),
          last: formatDay(latestDay),
        })
      "
    >
      <UInput
        v-model="wanted.firstDay"
        type="date"
        :min="today"
        :max="latestDay"
        class="w-44"
        :ui="{ base: 'font-mono' }"
      />
    </UFormField>
    <UFormField
      name="lastDay"
      :label="t('request.lastDay')"
      :error="
        wrong.has('lastDay') &&
        t('request.lastDayInvalid', {
          first: formatDay(earliestEnd),
          last: formatDay(latestDay),
        })
      "
    >
      <UInput
        v-model="wanted.lastDay"
        type="date"
        :min="earliestEnd"
        :max="latestDay"
        class="w-44"
        :ui="{ base: 'font-mono' }"
      />
    </UFormField>
    <p v-if="general" class="text-danger rail:col-span-2" role="alert">
      {{ general }}
    </p>
    <div class="rail:col-span-2">
      <UButton type="submit" :loading="saving">{{
        t("settings.deputy.choose")
      }}</UButton>
    </div>
  </form>
</template>
