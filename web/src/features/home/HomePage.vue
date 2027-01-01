<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed } from "vue";

import { lifeOf } from "../../components/life";
import LoadFailed from "../../components/LoadFailed.vue";
import LoadingRows from "../../components/LoadingRows.vue";
import { plural, t } from "../../i18n";
import PageTitle from "../../shell/PageTitle.vue";
import AssignmentList from "../access/AssignmentList.vue";
import { useAssignments } from "../access/queries";
import ApprovalRow from "../approvals/ApprovalRow.vue";
import { useApprovals } from "../approvals/queries";
import { useReviews } from "../reviews/queries";
import ReviewRow from "../reviews/ReviewRow.vue";
import { useTasks } from "../tasks/queries";

/** What waits for the person, what ends soon, and what they have. */
const shown = 5;
const { data: open, error: openError, refetch: openAgain } = useApprovals();
const { data: held, error: heldError, refetch: heldAgain } = useAssignments();

const {
  data: reviewed,
  error: reviewError,
  refetch: reviewAgain,
} = useReviews();
/** Those in which something is open that this person can decide. */
const reviews = computed(
  () => reviewed.value?.reviews.filter(({ waiting }) => waiting > 0) ?? [],
);

const { data: todo, error: todoError, refetch: todoAgain } = useTasks();

/** Everything appears together, so that nothing moves. */
const loading = computed(
  () =>
    (!open.value && !openError.value) ||
    (!reviewed.value && !reviewError.value) ||
    (!todo.value && !todoError.value) ||
    (!held.value && !heldError.value),
);
const today = computed(() => held.value?.today ?? "");
const lists = computed(() => {
  const all = (held.value?.assignments ?? []).map((one) => ({
    one,
    soon: lifeOf({ ...one, today: today.value }).state !== "running",
  }));
  const pick = (soon: boolean) =>
    all.filter((entry) => entry.soon === soon).map(({ one }) => one);
  return [
    {
      id: "soon",
      title: t("home.soon"),
      assignments: pick(true).toSorted((a, b) =>
        a.lastDay.localeCompare(b.lastDay),
      ),
    },
    { id: "mine", title: t("access.title"), assignments: pick(false) },
  ].filter(({ assignments }) => assignments.length > 0);
});
</script>

<template>
  <div class="flex max-w-240 flex-wrap items-center justify-between gap-2">
    <PageTitle :text="t('home.title')" />
    <UButton :to="{ name: 'request' }" icon="i-lucide-plus">{{
      t("request.title")
    }}</UButton>
  </div>
  <div class="mt-4 max-w-240 space-y-8">
    <section
      v-if="
        !loading &&
        ((open ? open.approvals.length : openError) ||
          (reviewed ? reviews.length : reviewError) ||
          (todo ? todo.tasks.length : todoError))
      "
      aria-labelledby="waiting"
      class="space-y-3"
    >
      <h2 id="waiting" class="text-16 font-semibold">
        {{ t("home.waiting") }}
      </h2>
      <LoadFailed
        v-if="openError && !open"
        :error="openError"
        @again="openAgain()"
      />
      <LoadFailed
        v-if="reviewError && !reviewed"
        :error="reviewError"
        @again="reviewAgain()"
      />
      <LoadFailed
        v-if="todoError && !todo"
        :error="todoError"
        @again="todoAgain()"
      />
      <RouterLink
        v-if="todo?.tasks.length"
        :to="{ name: 'tasks' }"
        class="flex min-h-11 items-center justify-between gap-3 rounded-card border border-line bg-surface px-4 py-2.5 hover:bg-raised-hover"
      >
        <span class="font-medium">{{ t("tasks.title") }}</span>
        <span class="text-muted">{{
          plural("tasks.waiting", todo.tasks.length)
        }}</span>
      </RouterLink>
      <ul
        v-if="reviews.length"
        class="divide-y divide-line rounded-card border border-line bg-surface"
      >
        <li v-for="one in reviews" :key="one.id">
          <RouterLink
            :to="{ name: 'review', params: { id: one.id } }"
            class="flex min-h-11 items-center justify-between gap-3 px-4 py-2.5 -outline-offset-2 hover:bg-raised-hover"
          >
            <ReviewRow :review="one" />
          </RouterLink>
        </li>
      </ul>
      <template v-if="open?.approvals.length">
        <ul
          class="divide-y divide-line rounded-card border border-line bg-surface"
        >
          <li v-for="one in open.approvals.slice(0, shown)" :key="one.id">
            <RouterLink
              :to="{ name: 'approval', params: { id: one.id } }"
              class="flex min-h-11 items-center justify-between gap-3 px-4 py-2.5 -outline-offset-2 hover:bg-raised-hover"
            >
              <ApprovalRow :approval="one" />
            </RouterLink>
          </li>
        </ul>
        <UButton
          v-if="open.approvals.length > shown"
          :to="{ name: 'approvals' }"
          color="neutral"
          variant="ghost"
          >{{ plural("home.allWaiting", open.approvals.length) }}</UButton
        >
      </template>
    </section>
    <LoadFailed
      v-if="!loading && heldError && !held"
      :error="heldError"
      @again="heldAgain()"
    />
    <LoadingRows v-else-if="loading || !held" />
    <p v-else-if="lists.length === 0" class="text-muted">
      {{ t("access.empty") }}
    </p>
    <section
      v-for="list in loading ? [] : lists"
      :key="list.id"
      :aria-labelledby="list.id"
      class="space-y-3"
    >
      <h2 :id="list.id" class="text-16 font-semibold">{{ list.title }}</h2>
      <AssignmentList :assignments="list.assignments" :today="today" />
    </section>
  </div>
</template>
