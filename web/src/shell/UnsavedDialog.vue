<script setup lang="ts">
import { computed, onScopeDispose } from "vue";

import ConfirmDialog from "../components/ConfirmDialog.vue";
import { t } from "../i18n";
import { answerQuestion, asking, closeQuestion } from "./unsaved";

/** Asks before somebody leaves a form with something that is not saved. */
let leave = false;
const open = computed({
  get: () => asking.value,
  set: (wanted) => {
    if (!wanted) closeQuestion();
  },
});
function discard(): void {
  leave = true;
  closeQuestion();
}
// Runs when the dialog gives the focus back. Before that, it would take it from the new page.
function closed(): void {
  const answer = leave;
  leave = false;
  answerQuestion(answer);
}
// The session has ended, and the form with it. What was wanted then must not happen in the next one.
onScopeDispose(() => {
  answerQuestion(false);
});
</script>

<template>
  <ConfirmDialog
    v-model:open="open"
    :title="t('unsaved.title')"
    :description="t('unsaved.description')"
    :action="t('unsaved.discard')"
    :cancel="t('unsaved.stay')"
    destructive
    :running="false"
    problem=""
    @confirmed="discard"
    @closed="closed"
  />
</template>
