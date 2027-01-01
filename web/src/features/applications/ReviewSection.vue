<script setup lang="ts">
import { nextTick, ref } from "vue";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import { failureText, plural, t, textOf } from "../../i18n";
import { formatDay } from "../../i18n/format";
import { type Details, useBeginReview } from "./queries";

/** How often the access to an application is reviewed, and the review that is under way. */
const { application } = defineProps<{ application: Details }>();
const {
  mutateAsync: begin,
  isLoading: beginning,
  error: problem,
  reset,
} = useBeginReview(application.id);

const title = ref<HTMLElement>();
async function run(): Promise<void> {
  await begin();
  // The button is gone.
  await nextTick();
  title.value?.focus();
}
</script>

<template>
  <h3 ref="title" tabindex="-1" class="text-16 font-semibold outline-none">
    {{ t("reviews.section.title") }}
  </h3>
  <p class="mt-2 text-muted">{{ t("reviews.section.description") }}</p>
  <p class="mt-2">
    {{
      application.reviewMonths && application.nextReview
        ? t("reviews.section.next", {
            schedule: plural(
              "reviews.schedule.months",
              application.reviewMonths,
            ),
            day: formatDay(application.nextReview),
          })
        : t("reviews.section.never")
    }}
  </p>
  <p v-if="application.openReview" class="mt-2">
    <RouterLink
      :to="{ name: 'review', params: { id: application.openReview.id } }"
      class="text-accent underline-offset-4 hover:underline"
      >{{
        t("reviews.section.open", {
          day: formatDay(application.openReview.lastDay),
        })
      }}</RouterLink
    >
  </p>
  <ConfirmedButton
    v-else-if="
      application.status === 'active' || application.connection === 'manual'
    "
    :title="t('reviews.begin.title', { name: textOf(application.name) })"
    :description="t('reviews.begin.description')"
    :action="t('reviews.begin.action')"
    :destructive="false"
    :run="run"
    :running="beginning"
    :problem="problem ? failureText(problem) : ''"
    class="mt-4"
    @asked="reset"
  />
</template>
