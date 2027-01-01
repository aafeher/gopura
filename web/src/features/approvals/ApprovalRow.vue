<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";

import { t, textOf } from "../../i18n";
import { formatDate } from "../../i18n/format";
import type { Approval } from "./queries";

/** An open request in a list: who, what, and since when. */
defineProps<{ approval: Approval }>();
</script>

<template>
  <span class="block min-w-0">
    <span class="block font-medium wrap-anywhere">{{
      approval.person.displayName
    }}</span>
    <span class="block text-muted wrap-anywhere">{{
      t("request.roleTitle", {
        application: textOf(approval.application.name),
        role: textOf(approval.role.name),
      })
    }}</span>
    <span
      v-if="approval.excludedBy.length"
      class="mt-1 flex items-start gap-2 text-warning"
      ><UIcon name="i-lucide-triangle-alert" class="mt-0.5 size-4 shrink-0" />{{
        t("approvals.conflict")
      }}</span
    >
  </span>
  <time :datetime="approval.createdAt" class="shrink-0 text-12 text-muted">{{
    formatDate(approval.createdAt)
  }}</time>
</template>
