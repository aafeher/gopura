<script setup lang="ts">
import type { components } from "../api/generated/schema";
import { t } from "../i18n";
import { formatTime } from "../i18n/format";

type Decision = components["schemas"]["StepDecision"];

/** What was decided about a request, step by step, with the words that came with it. */
defineProps<{ decisions: Decision[] }>();

function text({ result, by, at }: Decision): string {
  const values = { name: by.displayName, time: formatTime(at) };
  return result === "approve"
    ? t("access.request.approved", values)
    : t("access.request.rejected", values);
}
</script>

<template>
  <ol class="space-y-3">
    <li v-for="(decision, at) in decisions" :key="at" class="space-y-3">
      <p>{{ text(decision) }}</p>
      <p
        v-if="decision.comment"
        class="border-s-2 border-line-strong ps-3 whitespace-pre-line wrap-anywhere"
      >
        {{ decision.comment }}
      </p>
    </li>
  </ol>
</template>
