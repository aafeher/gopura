<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";

import CopyValue from "../../components/CopyValue.vue";
import { failureText, t } from "../../i18n";
import { formatDate } from "../../i18n/format";
import { useSamlCertificate } from "./queries";

/** The certificate of the sign-in service. It is long, so the page shows only until when it is valid. */
defineProps<{ label: string }>();

const { data: certificate, error, refetch } = useSamlCertificate();
</script>

<template>
  <div v-if="error" class="py-2.5" role="alert">
    <p class="mb-2 text-danger">{{ failureText(error) }}</p>
    <UButton color="neutral" variant="outline" @click="refetch()">{{
      t("list.again")
    }}</UButton>
  </div>
  <CopyValue
    v-else-if="certificate"
    :value="certificate.certificate"
    :label="label"
    :shown="
      t('applications.connect.certificateUntil', {
        date: formatDate(certificate.validUntil),
      })
    "
  />
  <div v-else aria-hidden="true" class="py-2.5">
    <USkeleton class="h-5 w-48" />
  </div>
</template>
