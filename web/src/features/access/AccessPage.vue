<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed, nextTick, ref } from "vue";

import LoadFailed from "../../components/LoadFailed.vue";
import LoadingRows from "../../components/LoadingRows.vue";
import { t } from "../../i18n";
import PageTitle from "../../shell/PageTitle.vue";
import AssignmentList from "./AssignmentList.vue";
import { useAssignments, useRequests } from "./queries";
import RequestItem from "./RequestItem.vue";

/** What the person has and for how long, and below it what they have asked for. */
const { data: held, error: heldError, refetch: heldAgain } = useAssignments();
const {
  data: pages,
  error: requestsError,
  refetch: requestsAgain,
  hasNextPage,
  loadNextPage,
} = useRequests();
const requests = computed(() =>
  pages.value?.pages.flatMap((page) => page.requests),
);
const loadingMore = ref(false);
const items = ref<InstanceType<typeof RequestItem>[]>([]);
async function more(): Promise<void> {
  const before = items.value.length;
  loadingMore.value = true;
  await loadNextPage();
  loadingMore.value = false;
  await nextTick();
  // The button moves down or disappears, so the focus goes to the first new request.
  items.value[before]?.focus();
}
</script>

<template>
  <div class="flex max-w-240 flex-wrap items-center justify-between gap-2">
    <PageTitle :text="t('access.title')" />
    <UButton :to="{ name: 'request' }" icon="i-lucide-plus">{{
      t("request.title")
    }}</UButton>
  </div>
  <div class="mt-4 max-w-240 space-y-8">
    <section :aria-label="t('access.title')" :aria-busy="!held && !heldError">
      <LoadFailed
        v-if="heldError && !held"
        :error="heldError"
        @again="heldAgain()"
      />
      <LoadingRows v-else-if="!held" />
      <p v-else-if="held.assignments.length === 0" class="text-muted">
        {{ t("access.empty") }}
      </p>
      <AssignmentList
        v-else
        :assignments="held.assignments"
        :today="held.today"
      />
    </section>
    <section
      v-if="requestsError || requests?.length"
      aria-labelledby="requests"
      class="space-y-3"
    >
      <h2 id="requests" class="text-16 font-semibold">
        {{ t("access.request.title") }}
      </h2>
      <ul
        v-if="requests?.length"
        class="divide-y divide-line rounded-card border border-line bg-surface"
      >
        <RequestItem
          v-for="one in requests"
          ref="items"
          :key="one.id"
          :request="one"
        />
      </ul>
      <LoadFailed
        v-if="requestsError"
        :error="requestsError"
        @again="requestsAgain()"
      />
      <UButton
        v-else-if="hasNextPage"
        color="neutral"
        variant="ghost"
        :loading="loadingMore"
        @click="more"
        >{{ t("list.more") }}</UButton
      >
    </section>
  </div>
</template>
