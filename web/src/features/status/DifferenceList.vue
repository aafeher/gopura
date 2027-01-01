<script setup lang="ts">
import { nextTick, ref } from "vue";

import LoadFailed from "../../components/LoadFailed.vue";
import { t } from "../../i18n";
import DifferenceRow from "./DifferenceRow.vue";
import { useDifferences, useForget } from "./queries";

/** What the daily check has found. Without a difference there is nothing to see. */
const { data, error, refetch } = useDifferences();

const title = ref<HTMLElement>();
const forget = useForget();
/** What the last click has led to. */
const result = ref("");
/** The button that had the focus disappears. */
async function settled(id: string, problem: string): Promise<void> {
  result.value = problem || t("drift.done");
  forget(id);
  await nextTick();
  title.value?.focus();
}
</script>

<template>
  <LoadFailed
    v-if="error && !data"
    class="mt-4"
    :error="error"
    @again="refetch()"
  />
  <section
    v-else-if="data?.differences.length || result"
    aria-labelledby="differences"
    class="mt-6 mb-6"
  >
    <h2
      id="differences"
      ref="title"
      tabindex="-1"
      class="text-16 font-semibold outline-none"
    >
      {{ t("drift.title") }}
    </h2>
    <p v-if="data?.differences.length" class="mt-1 text-muted">
      {{ t("drift.description") }}
    </p>
    <p role="status" class="mt-1">{{ result }}</p>
    <ul
      v-if="data?.differences.length"
      class="mt-4 divide-y divide-line rounded-card border border-line bg-surface"
    >
      <li
        v-for="difference in data.differences"
        :key="difference.id"
        class="p-4"
      >
        <DifferenceRow
          :difference="difference"
          @settled="(problem) => settled(difference.id, problem)"
        />
      </li>
    </ul>
  </section>
</template>
