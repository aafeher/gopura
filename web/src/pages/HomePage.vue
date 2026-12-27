<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";

import { t } from "../i18n";
</script>

<template>
  <main
    class="flex min-h-dvh flex-col items-center justify-center gap-2 p-4 text-center"
  >
    <div class="flex items-center gap-3">
      <UIcon name="i-lucide-key-round" class="size-5 text-accent" />
      <h1 class="text-22 font-semibold">Gopura</h1>
    </div>
    <p class="text-muted">{{ t("home.purpose") }}</p>
  </main>
</template>
