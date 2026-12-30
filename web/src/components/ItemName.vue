<script setup lang="ts">
/** A person or an application, wherever one appears in a list: the name, and what tells two with the same name apart. */
defineProps<{ name: string; id: string }>();
</script>

<template>
  <span class="block min-w-0">
    <span class="block font-medium wrap-anywhere">{{ name }}</span>
    <span class="block font-mono text-12 text-muted wrap-anywhere">{{
      id
    }}</span>
  </span>
</template>
