<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";

import PageTitle from "./PageTitle.vue";

/** A page without the navigation, for somebody who is not signed in. The button belongs into "action". */
defineProps<{ title: string }>();
</script>

<template>
  <main
    class="mx-auto flex min-h-dvh max-w-160 flex-col items-start justify-center p-4"
  >
    <UIcon name="i-lucide-key-round" class="mb-6 size-8 text-accent" />
    <PageTitle :text="title" />
    <div class="mt-2 mb-6 space-y-4 text-muted"><slot /></div>
    <slot name="action" />
  </main>
</template>
