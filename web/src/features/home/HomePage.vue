<script setup lang="ts">
import { t } from "../../i18n";
import PageTitle from "../../shell/PageTitle.vue";
</script>

<template>
  <PageTitle :text="t('home.title')" />
  <p class="mt-2 text-muted">{{ t("home.empty") }}</p>
</template>
