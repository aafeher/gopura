<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";

import AccessBar from "../../components/AccessBar.vue";
import RoleName from "../../components/RoleName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { t, textOf } from "../../i18n";
import type { Assignment } from "./queries";

/** Roles that the person has, each with the time that is left. */
defineProps<{ assignments: Assignment[]; today: string }>();
</script>

<template>
  <ul class="divide-y divide-line rounded-card border border-line bg-surface">
    <li
      v-for="one in assignments"
      :key="one.id"
      class="grid items-center gap-x-6 gap-y-3 p-4 rail:grid-cols-5"
    >
      <span class="flex items-start justify-between gap-3 rail:col-span-2">
        <RoleName :application="one.application" :role="one.role" />
        <StatusBadge v-if="one.status !== 'active'" :status="one.status" />
      </span>
      <AccessBar
        class="rail:col-span-2"
        :since="one.since"
        :last-day="one.lastDay"
        :today="today"
      />
      <!-- Otherwise the application lets nobody in. -->
      <UButton
        v-if="one.status === 'active'"
        :to="one.url"
        target="_blank"
        rel="noreferrer"
        color="neutral"
        variant="outline"
        trailing-icon="i-lucide-external-link"
        class="justify-self-start rail:justify-self-end"
        :aria-label="
          t('access.openLabel', { name: textOf(one.application.name) })
        "
        >{{ t("access.open") }}</UButton
      >
    </li>
  </ul>
</template>
