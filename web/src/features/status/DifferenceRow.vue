<script setup lang="ts">
import { computed } from "vue";

import { RequestFailed } from "../../api/client";
import ConfirmedButton from "../../components/ConfirmedButton.vue";
import ItemName from "../../components/ItemName.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatMoment } from "../../i18n/format";
import { type Difference, useCorrect } from "./queries";

/** One access that is not as it is approved, and the button that makes it so. */
const { difference } = defineProps<{ difference: Difference }>();
/** Settled: there is nothing to do any more. The problem says why, if it was not this click. */
const emit = defineEmits<{ settled: [problem: string] }>();

const correct = useCorrect(difference.id);
async function run(): Promise<void> {
  let problem = "";
  try {
    await correct.mutateAsync();
  } catch (error) {
    // Somebody else was faster, or a check has not found it any more. Otherwise the question says why.
    if (
      !(error instanceof RequestFailed) ||
      error.problem.code !== "request.not_found"
    )
      throw error;
    problem = t("drift.gone");
  }
  // The button is gone together with its question.
  emit("settled", problem);
}
const extra = computed(() => difference.kind === "extra");
const about = computed(() => ({
  name: difference.person?.displayName ?? difference.account,
  role: difference.role ? textOf(difference.role.name) : difference.roleKey,
  application: textOf(difference.application.name),
}));
</script>

<template>
  <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
    <div class="min-w-0">
      <ItemName
        :id="difference.person?.username ?? difference.account"
        :name="difference.person?.displayName ?? t('drift.unknownAccount')"
      />
      <p class="mt-1 wrap-anywhere">
        {{ about.application }}: {{ about.role }}
      </p>
      <p class="text-muted">{{ t(extra ? "drift.extra" : "drift.missing") }}</p>
      <p class="text-12 text-muted">
        {{ t("drift.since", { time: formatMoment(difference.since) }) }}
      </p>
    </div>
    <ConfirmedButton
      :title="t(extra ? 'drift.take.title' : 'drift.give.title', about)"
      :description="
        t(extra ? 'drift.take.description' : 'drift.give.description', about)
      "
      :action="t(extra ? 'drift.take.action' : 'drift.give.action')"
      :aria-label="t(extra ? 'drift.take.one' : 'drift.give.one', about)"
      :destructive="extra"
      :run="run"
      :running="correct.isLoading.value"
      :problem="correct.error.value ? failureText(correct.error.value) : ''"
      @asked="correct.reset"
    />
  </div>
</template>
