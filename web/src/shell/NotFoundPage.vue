<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";

import { t } from "../i18n";
import PageTitle from "./PageTitle.vue";
</script>

<template>
  <PageTitle :text="t('notFound.title')" />
  <p class="mt-2 mb-6 text-muted">{{ t("notFound.description") }}</p>
  <UButton :to="{ name: 'home' }">{{ t("notFound.home") }}</UButton>
</template>
