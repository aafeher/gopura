<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { ref } from "vue";

import { RequestFailed } from "../../api/client";
import ConfirmedButton from "../../components/ConfirmedButton.vue";
import CopyValue from "../../components/CopyValue.vue";
import { failureText, t } from "../../i18n";
import { clientSecret } from "./queries";

/** The client secret, on request. It is gone when the page closes. */
const { id } = defineProps<{ id: string; name: string }>();

const secret = ref("");
/** Counts the renewals. What was asked before one is no longer the secret. */
let renewals = 0;
const showing = ref(false);
const problem = ref("");
async function show(): Promise<void> {
  if (showing.value) return;
  const before = renewals;
  showing.value = true;
  problem.value = "";
  try {
    const answer = await clientSecret(id, false);
    if (before === renewals) secret.value = answer;
  } catch (error) {
    if (before === renewals) problem.value = failureText(error);
  } finally {
    showing.value = false;
  }
}

const renewing = ref(false);
const renewed = ref(false);
const renewProblem = ref("");
async function renew(): Promise<void> {
  renewals++;
  renewing.value = true;
  renewed.value = false;
  renewProblem.value = "";
  problem.value = "";
  try {
    secret.value = await clientSecret(id, true);
    renewed.value = true;
  } catch (error) {
    // Only a clear refusal means that the earlier one still works.
    const refused =
      error instanceof RequestFailed && error.problem.status < 500;
    renewProblem.value = refused
      ? failureText(error)
      : t("applications.secret.uncertain");
    if (!refused) {
      secret.value = "";
      // Also on the page: the dialog may be closed already.
      problem.value = renewProblem.value;
    }
    throw error;
  } finally {
    renewing.value = false;
  }
}
function hide(): void {
  secret.value = "";
  renewed.value = false;
}
</script>

<template>
  <div>
    <CopyValue
      v-if="secret"
      :key="secret"
      :value="secret"
      :label="t('applications.connect.secret')"
    />
    <p v-else class="py-2.5 text-muted">{{ t("applications.secret.note") }}</p>
    <div role="status">
      <p v-if="renewed && secret" class="mb-2 text-warning">
        {{ t("applications.secret.renewed") }}
      </p>
    </div>
    <p v-if="problem" class="mb-2 text-danger" role="alert">{{ problem }}</p>
    <div class="flex flex-wrap gap-2">
      <UButton
        color="neutral"
        variant="outline"
        :loading="showing"
        :disabled="renewing"
        @click="secret ? hide() : show()"
        >{{
          secret ? t("applications.secret.hide") : t("applications.secret.show")
        }}</UButton
      >
      <ConfirmedButton
        :title="t('applications.secret.renewTitle', { name })"
        :description="t('applications.secret.renewDescription')"
        :action="t('applications.secret.renew')"
        destructive
        :run="renew"
        :running="renewing"
        :problem="renewProblem"
        @asked="renewProblem = ''"
      />
    </div>
  </div>
</template>
