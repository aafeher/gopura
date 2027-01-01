<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed } from "vue";

import { RequestFailed } from "../../api/client";
import ConfirmedButton from "../../components/ConfirmedButton.vue";
import ItemName from "../../components/ItemName.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatMoment } from "../../i18n/format";
import { type Task, useFinish } from "./queries";

/** What is to be done for one person in one application, and the button that says it is done. */
const { task } = defineProps<{ task: Task }>();
/** Settled: there is nothing to do any more. The problem says why, if it was not this click. */
const emit = defineEmits<{
  settled: [problem: string];
  /** The question is open, or closed again. */
  asking: [open: boolean];
}>();

const finish = useFinish(task.id);
async function run(): Promise<void> {
  let problem = "";
  try {
    await finish.mutateAsync();
  } catch (error) {
    // Otherwise the question says why.
    if (
      !(error instanceof RequestFailed) ||
      !["task.closed", "request.not_found"].includes(error.problem.code)
    )
      throw error;
    problem = failureText(error);
  }
  // The button is gone together with its question.
  emit("settled", problem);
}
const gives = computed(() => task.kind === "give");
const about = computed(() => ({
  name: task.person.displayName,
  role: textOf(task.role.name),
  application: textOf(task.application.name),
}));
</script>

<template>
  <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
    <div class="min-w-0">
      <p class="font-medium wrap-anywhere">{{ about.application }}</p>
      <p class="mb-1 wrap-anywhere">
        {{ t(gives ? "tasks.give" : "tasks.take", about) }}
      </p>
      <ItemName :id="task.person.username" :name="task.person.displayName" />
      <p class="text-12 text-muted">
        {{ t("tasks.since", { time: formatMoment(task.since) }) }}
      </p>
    </div>
    <div class="flex flex-wrap gap-2">
      <UButton
        :to="task.url"
        target="_blank"
        rel="noreferrer"
        color="neutral"
        variant="ghost"
        trailing-icon="i-lucide-external-link"
        >{{ t("tasks.open", about)
        }}<span class="sr-only">{{ t("applications.newTab") }}</span></UButton
      >
      <ConfirmedButton
        :title="t(gives ? 'tasks.giveTitle' : 'tasks.takeTitle', about)"
        :description="t('tasks.question', about)"
        :action="t('tasks.action')"
        :answer="t('tasks.confirm')"
        :aria-label="t(gives ? 'tasks.giveOne' : 'tasks.takeOne', about)"
        :destructive="false"
        :run="run"
        :running="finish.isLoading.value"
        :problem="finish.error.value ? failureText(finish.error.value) : ''"
        @asked="
          finish.reset();
          emit('asking', true);
        "
        @closed="emit('asking', false)"
      />
    </div>
  </div>
</template>
