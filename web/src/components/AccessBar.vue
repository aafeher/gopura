<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed } from "vue";

import { plural, t } from "../i18n";
import { formatDay } from "../i18n/format";
import { lifeOf } from "./life";

/** The life of an access: granted, now, end. The words say the same as the thin bar. */
const props = defineProps<{
  /** A point in time, or a day. */
  since: string;
  lastDay: string;
  /** The day that it is for the organization. */
  today: string;
}>();
const life = computed(() => lifeOf(props));
const looks = {
  running: { bar: "fill-accent", words: "text-muted" },
  soon: { bar: "fill-warning", words: "text-warning" },
  over: { bar: "", words: "text-muted" },
} as const;
const left = computed(() => {
  if (life.value.state === "over") return t("access.over");
  return life.value.daysLeft === 0
    ? t("access.today")
    : plural("access.daysLeft", life.value.daysLeft);
});
</script>

<template>
  <span class="block">
    <span
      class="flex flex-wrap items-baseline justify-between gap-x-3 text-12 text-muted"
    >
      <span>{{ t("access.until", { day: formatDay(lastDay) }) }}</span>
      <span :class="looks[life.state].words">
        <UIcon
          v-if="life.state === 'soon'"
          name="i-lucide-clock"
          class="me-1 inline-block size-4 align-text-bottom"
        />{{ left }}
      </span>
    </span>
    <!-- What is over is on the left, what is left on the right. -->
    <svg
      aria-hidden="true"
      viewBox="0 0 100 1"
      preserveAspectRatio="none"
      class="mt-1.5 h-1 w-full rounded-chip bg-line-strong"
    >
      <rect
        :x="100 - life.rest * 100"
        :width="life.rest * 100"
        height="1"
        :class="looks[life.state].bar"
      />
    </svg>
  </span>
</template>
