<script setup lang="ts">
import type { components } from "../api/generated/schema";
import { textOf } from "../i18n";

/** A role, wherever one appears in a list: the application, and what somebody may do there. */
type Named = Pick<components["schemas"]["Named"], "name">;
defineProps<{ application: Named; role: Named }>();
</script>

<template>
  <span class="block min-w-0">
    <span class="block font-medium wrap-anywhere">{{
      textOf(application.name)
    }}</span>
    <span class="block text-muted wrap-anywhere">{{ textOf(role.name) }}</span>
  </span>
</template>
