<script setup lang="ts">
import USkeleton from "@nuxt/ui/components/Skeleton.vue";

import { t } from "../i18n";
</script>

<template>
  <div class="divide-y divide-line rounded-card border border-line bg-surface">
    <span class="sr-only" role="status">{{ t("list.loading") }}</span>
    <div v-for="row in 3" :key="row" aria-hidden="true" class="space-y-2 p-4">
      <USkeleton class="h-4 w-40" />
      <USkeleton class="h-3 w-24" />
    </div>
  </div>
</template>
