<script setup lang="ts">
import UApp from "@nuxt/ui/components/App.vue";

import { libraryLocale } from "./i18n";
</script>

<template>
  <UApp :locale="libraryLocale">
    <RouterView />
  </UApp>
</template>
