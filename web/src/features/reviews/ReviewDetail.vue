<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed, nextTick, ref } from "vue";
import { useRoute } from "vue-router";

import LoadFailed from "../../components/LoadFailed.vue";
import { t, textOf } from "../../i18n";
import { formatDay, formatNumber } from "../../i18n/format";
import { session } from "../../session";
import { focusTitle } from "../../shell/focus";
import { useReview } from "./queries";
import ReviewItem from "./ReviewItem.vue";

/** A review, row by row: keep or remove. The page beside the list makes a new one of these for each review. */
const route = useRoute();
const id = String(route.params["id"]);
const { data: review, error, refetch } = useReview(id);
const name = computed(() =>
  review.value
    ? t("reviews.of", { application: textOf(review.value.application.name) })
    : t("reviews.title"),
);
/** Why the person decides although it is the turn of somebody else. */
const insteadOf = computed(() => {
  const owner = review.value?.owner;
  const me = session.value.state === "open" ? session.value.personId : "";
  // The owner does not decide about their own access, so nobody takes their place there.
  const instead = review.value?.items.some(
    (item) => item.mayDecide && !item.result && item.person.id !== owner?.id,
  );
  return instead && !review.value?.closed && owner && owner.id !== me
    ? t("reviews.inPlaceOf", { name: owner.displayName })
    : "";
});

const list = ref<HTMLElement>();
/** Why a decision did not count, if the row cannot say it because there is nothing to decide any more. */
const problem = ref("");
async function failed(assignmentId: string, at: number, text: string) {
  await refetch();
  const item = review.value?.items.find(
    (one) => one.assignmentId === assignmentId,
  );
  if (item && !item.result && !review.value?.closed) return;
  problem.value = text;
  await next(item ? at : at - 1);
}
async function decided(at: number): Promise<void> {
  problem.value = "";
  await next(at);
}
/** The next open row gets the focus, and after the last one the first that is left. */
async function next(at: number): Promise<void> {
  await nextTick();
  const rows = [...(list.value?.children ?? [])];
  const open = [...rows.slice(at + 1), ...rows.slice(0, at + 1)]
    .map((row) => row.querySelector<HTMLElement>("[data-open]"))
    .find(Boolean);
  if (open) open.focus();
  else focusTitle();
}
</script>

<template>
  <section
    class="max-w-200 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      tabindex="-1"
      data-title
      class="text-18 font-semibold wrap-anywhere outline-none"
    >
      {{ name }}
    </h2>
    <LoadFailed
      v-if="error && !review"
      class="mt-2"
      :error="error"
      @again="refetch()"
    />
    <div v-else-if="!review" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-5 w-64" />
    </div>
    <template v-else>
      <p class="mt-2 text-muted">
        {{
          review.closed
            ? t("reviews.closed")
            : t("reviews.description", { day: formatDay(review.lastDay) })
        }}
      </p>
      <p role="status" class="mt-4 text-12 text-muted">
        {{
          t("reviews.progress", {
            decided: formatNumber(review.decided),
            total: formatNumber(review.total),
          })
        }}
      </p>
      <!-- The words above say the same. -->
      <svg
        aria-hidden="true"
        viewBox="0 0 100 1"
        preserveAspectRatio="none"
        class="mt-1.5 h-1 w-full rounded-chip bg-line-strong"
      >
        <rect
          :width="review.total ? (review.decided / review.total) * 100 : 100"
          height="1"
          class="fill-accent"
        />
      </svg>
      <p v-if="insteadOf" class="mt-4 flex items-start gap-2">
        <UIcon name="i-lucide-info" class="mt-0.5 size-4 shrink-0 text-info" />
        {{ insteadOf }}
      </p>
      <p v-if="problem" role="alert" class="mt-4 text-danger">{{ problem }}</p>
      <ul ref="list" class="mt-4 divide-y divide-line border-t border-line">
        <li
          v-for="(item, at) in review.items"
          :key="item.assignmentId"
          class="py-3"
        >
          <ReviewItem
            :id="id"
            :item="item"
            :closed="review.closed"
            @decided="decided(at)"
            @failed="(text) => failed(item.assignmentId, at, text)"
          />
        </li>
      </ul>
    </template>
  </section>
</template>
