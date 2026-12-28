<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { onMounted } from "vue";

import { t } from "../../i18n";
import { signInAndReturn } from "../../session";
import { focusTitle } from "../../shell/focus";
import SinglePage from "../../shell/SinglePage.vue";

// It takes the place of a page by itself, so what had the focus is gone.
onMounted(focusTitle);
</script>

<template>
  <SinglePage :title="t('sessionEnded.title')">
    <p>{{ t("sessionEnded.description") }}</p>
    <template #action>
      <UButton @click="signInAndReturn">{{ t("signIn.action") }}</UButton>
    </template>
  </SinglePage>
</template>
