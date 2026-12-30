<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";

import { failureText, t } from "../i18n";

/** In the place of something that could not be loaded: why, and a way to try again. */
defineProps<{ error: unknown }>();
const emit = defineEmits<{ again: [] }>();
</script>

<template>
  <div role="alert">
    <p class="mb-4 text-danger">{{ failureText(error) }}</p>
    <UButton color="neutral" variant="outline" @click="emit('again')">{{
      t("list.again")
    }}</UButton>
  </div>
</template>
