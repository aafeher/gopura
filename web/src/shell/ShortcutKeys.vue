<script setup lang="ts">
import UKbd from "@nuxt/ui/components/Kbd.vue";

import { t } from "../i18n";
import { isSingleKey } from "./shortcuts";

defineProps<{ keys: readonly string[] }>();
</script>

<template>
  <span class="inline-flex items-center gap-1">
    <template v-for="(key, index) in keys" :key="index">
      <span
        v-if="index > 0 && isSingleKey({ keys })"
        class="text-12 text-muted"
      >
        {{ t("shortcuts.then") }}
      </span>
      <UKbd :value="key === 'mod' ? 'meta' : key" />
    </template>
  </span>
</template>
