<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import { t } from "../../i18n";
import { prove, signIn } from "../../session";
import SinglePage from "../../shell/SinglePage.vue";

const route = useRoute();
// The reasons of internal/api/sign_in.go.
const reason = computed(() => {
  switch (route.query["reason"]) {
    case "busy":
      return t("signIn.failed.busy");
    case "expired":
      return t("signIn.failed.expired");
    case "unavailable":
      return t("signIn.failed.unavailable");
    default:
      return t("signIn.failed.failed");
  }
});
/** Who had to prove again who they are still has to. */
function again(): void {
  if (route.query["again"] === "true") prove();
  else signIn();
}
</script>

<template>
  <SinglePage :title="t('signIn.failed.title')">
    <p>{{ reason }}</p>
    <template #action>
      <UButton @click="again">{{ t("signIn.again") }}</UButton>
    </template>
  </SinglePage>
</template>
