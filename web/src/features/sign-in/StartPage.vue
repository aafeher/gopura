<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { watch } from "vue";

import { t } from "../../i18n";
import { openSession } from "../../session";
import { focusTitle } from "../../shell/focus";
import SinglePage from "../../shell/SinglePage.vue";

/** Until it is known who is signed in. With a problem it offers to try again. */
const { problem } = defineProps<{ problem?: string | undefined }>();

// The button of the last try is gone, and the focus with it.
watch(
  () => problem,
  (now) => {
    if (now) focusTitle();
  },
);
</script>

<template>
  <SinglePage v-if="problem" :title="t('start.failed.title')">
    <p role="alert">{{ problem }}</p>
    <template #action>
      <UButton @click="openSession">{{ t("signIn.again") }}</UButton>
    </template>
  </SinglePage>
  <main v-else class="flex min-h-dvh items-center justify-center">
    <UIcon name="i-lucide-key-round" class="size-8 text-accent" />
    <h1 class="sr-only">{{ t("start.loading") }}</h1>
  </main>
</template>
