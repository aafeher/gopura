<script setup lang="ts">
import { t, textOf } from "../../i18n";
import { formatDay, formatNumber } from "../../i18n/format";
import type { Review } from "./queries";

/** A review in a list: of what, how far it is, and until when. */
defineProps<{ review: Review }>();
</script>

<template>
  <span class="block min-w-0">
    <span class="block font-medium wrap-anywhere">{{
      t("reviews.of", { application: textOf(review.application.name) })
    }}</span>
    <span class="block text-muted">{{
      t("reviews.progress", {
        decided: formatNumber(review.decided),
        total: formatNumber(review.total),
      })
    }}</span>
  </span>
  <time :datetime="review.lastDay" class="shrink-0 text-12 text-muted">{{
    t("access.until", { day: formatDay(review.lastDay) })
  }}</time>
</template>
