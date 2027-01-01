<script setup lang="ts">
import { nextTick } from "vue";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import { failureText, t } from "../../i18n";
import { focusTitle } from "../../shell/focus";
import { useEndExclusion } from "./queries";

/** Allows two roles together again, after a question. */
const { id, application, one, other } = defineProps<{
  id: string;
  /** The ID of the application whose page this is. */
  application: string;
  one: string;
  other: string;
}>();
const {
  mutateAsync: end,
  isLoading: running,
  error: problem,
  reset,
} = useEndExclusion(application);

async function run(): Promise<void> {
  await end(id);
  // The button is gone together with its row.
  await nextTick();
  focusTitle();
}
</script>

<template>
  <ConfirmedButton
    :title="t('applications.exclusions.endTitle', { one, other })"
    :description="t('applications.exclusions.endDescription')"
    :action="t('applications.exclusions.end')"
    :aria-label="t('applications.exclusions.endOne', { one, other })"
    :destructive="true"
    :run="run"
    :running="running"
    :problem="problem ? failureText(problem) : ''"
    @asked="reset"
  />
</template>
