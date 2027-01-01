<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import { computed, nextTick, ref } from "vue";

import { RequestFailed } from "../../api/client";
import { failureText, t } from "../../i18n";
import { lookAgain } from "../../session";
import { focusMistake, useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import { useSetLastDay } from "./queries";

/** When somebody is going to leave. The page makes a new one of these after every change. */
const {
  id,
  name,
  today,
  lastDay = "",
  saved,
} = defineProps<{
  id: string;
  name: string;
  today: string;
  lastDay?: string | undefined;
  /** No event: when it is saved, a new form has already taken the place of this one. */
  saved: () => unknown;
}>();

const {
  mutateAsync: save,
  isLoading: saving,
  error,
  reset,
  variables: wish,
} = useSetLastDay(id);
const form = ref<HTMLFormElement>();
const wanted = ref(lastDay);
const { changed } = useChanges(() => wanted.value);
const submission = useSubmission(form, changed);

const wrong = ref(false);
/** The day itself is wrong, not that there is one. */
const refused = computed(
  () =>
    wrong.value ||
    (error.value instanceof RequestFailed &&
      error.value.problem.errors?.some(
        ({ location }) => location === "body.lastDay",
      )),
);

/** An empty day says that the person stays. */
async function send(day: string): Promise<void> {
  if (saving.value) return;
  reset();
  wrong.value = false;
  await submission(
    () =>
      save(day).then(saved, (failure: unknown) => {
        // Perhaps the person here is no longer an administrator.
        void lookAgain();
        throw failure;
      }),
    () => undefined,
    () => t("people.lastDay.failed", { name }),
  );
}
/** A day that is only half typed is empty too. It must not remove the one that is there. */
function submit(): void {
  if (wanted.value && wanted.value === lastDay) {
    saved();
    return;
  }
  if (wanted.value >= today) {
    void send(wanted.value);
    return;
  }
  reset();
  wrong.value = true;
  void nextTick(() => {
    focusMistake(form.value);
  });
}
</script>

<template>
  <form
    ref="form"
    class="mt-4"
    novalidate
    autocomplete="off"
    @submit.prevent="submit"
  >
    <UFormField
      name="lastDay"
      :label="t('people.lastDay.title')"
      :help="t('people.lastDay.help')"
      :error="refused && t('people.lastDay.invalid')"
    >
      <UInput
        v-model="wanted"
        type="date"
        :min="today"
        class="w-44"
        :ui="{ base: 'font-mono' }"
      />
    </UFormField>
    <p v-if="error && !refused" class="mt-4 text-danger" role="alert">
      {{ failureText(error) }}
    </p>
    <div class="mt-4 flex flex-wrap gap-2">
      <UButton
        type="submit"
        color="neutral"
        variant="outline"
        :loading="saving && wish !== ''"
        >{{ t("people.lastDay.save") }}</UButton
      >
      <UButton
        v-if="lastDay"
        color="neutral"
        variant="ghost"
        :loading="saving && wish === ''"
        @click="send('')"
        >{{ t("people.lastDay.remove") }}</UButton
      >
    </div>
  </form>
</template>
