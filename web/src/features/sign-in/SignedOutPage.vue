<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { t } from "../../i18n";
import { lookAgain, session, signIn } from "../../session";
import SinglePage from "../../shell/SinglePage.vue";

const route = useRoute();
const router = useRouter();

// A bookmark or an old tab can lead here too. Then the person may be signed in, and the page would be wrong.
if (session.value.state === "unknown") void lookAgain();
watch(
  () => session.value.state,
  (state) => {
    if (state === "open") void router.replace({ name: "home" });
  },
);
</script>

<template>
  <SinglePage :title="t('signedOut.title')">
    <p
      v-if="route.query['everywhere'] === 'false'"
      class="flex items-start gap-2 text-warning"
    >
      <UIcon name="i-lucide-triangle-alert" class="mt-0.5 size-4 shrink-0" />
      {{ t("signedOut.stillOpen") }}
    </p>
    <p v-else>{{ t("signedOut.description") }}</p>
    <template #action>
      <UButton @click="signIn">{{ t("signIn.action") }}</UButton>
    </template>
  </SinglePage>
</template>
