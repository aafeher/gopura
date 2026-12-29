<script setup lang="ts">
import UApp from "@nuxt/ui/components/App.vue";
import { computed, watch } from "vue";
import { useRoute } from "vue-router";

import SessionEndedPage from "./features/sign-in/SessionEndedPage.vue";
import StartPage from "./features/sign-in/StartPage.vue";
import { libraryLocale } from "./i18n";
import { usePreferences } from "./preferences";
import { openSession, session, storedSettings } from "./session";
import AppShell from "./shell/AppShell.vue";

const route = useRoute();
const preferences = usePreferences();
const isPublic = computed(() => route.meta.public === true);

watch(
  isPublic,
  (open) => {
    if (!open && session.value.state === "unknown") void openSession();
  },
  { immediate: true },
);

watch(storedSettings, preferences.adopt);
</script>

<template>
  <UApp :locale="libraryLocale">
    <RouterView v-if="isPublic" />
    <AppShell
      v-else-if="session.state === 'open'"
      :display-name="session.displayName"
    />
    <SessionEndedPage v-else-if="session.state === 'ended'" />
    <StartPage
      v-else
      :problem="session.state === 'failed' ? session.reason : undefined"
    />
  </UApp>
</template>
