<script setup lang="ts">
import UApp from "@nuxt/ui/components/App.vue";

import { libraryLocale } from "./i18n";
import AppShell from "./shell/AppShell.vue";
</script>

<template>
  <UApp :locale="libraryLocale">
    <AppShell />
  </UApp>
</template>
