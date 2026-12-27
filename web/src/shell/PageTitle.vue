<script setup lang="ts">
defineProps<{ text: string }>();
</script>

<template>
  <!-- Receives the focus after a change of page, so that screen readers read it. -->
  <h1 tabindex="-1" class="text-22 font-semibold outline-none">{{ text }}</h1>
</template>
