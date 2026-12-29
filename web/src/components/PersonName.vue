<script setup lang="ts">
/** A person, wherever one appears: the name, and what tells two people with the same name apart. */
defineProps<{ name: string; username: string }>();
</script>

<template>
  <span class="block min-w-0">
    <span class="block font-medium wrap-anywhere">{{ name }}</span>
    <span class="block font-mono text-12 text-muted wrap-anywhere">{{
      username
    }}</span>
  </span>
</template>
