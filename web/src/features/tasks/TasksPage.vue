<script setup lang="ts">
import { nextTick, ref, watch } from "vue";

import LoadFailed from "../../components/LoadFailed.vue";
import LoadingRows from "../../components/LoadingRows.vue";
import { t } from "../../i18n";
import { focusTitle } from "../../shell/focus";
import PageTitle from "../../shell/PageTitle.vue";
import { useForget, useTasks } from "./queries";
import TaskRow from "./TaskRow.vue";

/** What the person can do by hand in applications that the portal cannot reach. */
const { data, error, refetch } = useTasks();
const forget = useForget();
/** What the last click has led to. */
const result = ref("");
/** The task whose question is open. */
const asking = ref("");
/** The button that had the focus disappears. */
async function settled(id: string, problem: string): Promise<void> {
  asking.value = "";
  result.value = problem || t("tasks.done");
  forget(id);
  await nextTick();
  focusTitle();
}
// Somebody else was faster, or the answer was lost on its way. The question disappears with its task.
watch(data, (list) => {
  const id = asking.value;
  if (id && list && !list.tasks.some((task) => task.id === id))
    void settled(id, t("tasks.gone"));
});
</script>

<template>
  <PageTitle :text="t('tasks.title')" />
  <div class="max-w-240">
    <p v-if="data?.tasks.length" class="mt-2 text-muted">
      {{ t("tasks.description") }}
    </p>
    <p role="status" class="mt-2">{{ result }}</p>
    <LoadFailed
      v-if="error && !data"
      class="mt-4"
      :error="error"
      @again="refetch()"
    />
    <LoadingRows v-else-if="!data" class="mt-4" />
    <p v-else-if="data.tasks.length === 0" class="mt-4 text-muted">
      {{ t("tasks.empty") }}
    </p>
    <ul
      v-else
      class="mt-4 divide-y divide-line rounded-card border border-line bg-surface"
    >
      <li v-for="task in data.tasks" :key="task.id" class="p-4">
        <TaskRow
          :task="task"
          @settled="(problem) => settled(task.id, problem)"
          @asking="(open) => (asking = open ? task.id : '')"
        />
      </li>
    </ul>
  </div>
</template>
