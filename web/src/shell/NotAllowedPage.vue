<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";

import { t } from "../i18n";
import PageTitle from "./PageTitle.vue";
</script>

<template>
  <PageTitle :text="t('notAllowed.title')" />
  <p class="mt-2 mb-6 text-muted">{{ t("notAllowed.description") }}</p>
  <UButton :to="{ name: 'home' }">{{ t("notAllowed.home") }}</UButton>
</template>
