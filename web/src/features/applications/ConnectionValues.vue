<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed } from "vue";

import type { components } from "../../api/generated/schema";
import CopyValue from "../../components/CopyValue.vue";
import { t, textOf } from "../../i18n";
import ClientSecret from "./ClientSecret.vue";

/** What somebody has to set in the application, so that people can sign in there. */
const { application } = defineProps<{
  application: components["schemas"]["ApplicationDetails"];
}>();

const values = computed(() => [
  {
    label: t("applications.connect.issuer"),
    values: [application.issuer],
  },
  {
    label: t("applications.connect.discovery"),
    values: [`${application.issuer}/.well-known/openid-configuration`],
    help: t("applications.connect.discoveryHelp"),
  },
  { label: t("applications.connect.clientId"), values: [application.key] },
  { label: t("applications.connect.secret"), secret: true, values: [] },
  {
    label: t("applications.connect.redirects"),
    values: application.redirectUris,
    help: t("applications.connect.redirectsHelp"),
  },
  {
    label: t("applications.connect.scopes"),
    values: ["openid profile email"],
  },
  {
    label: t("applications.connect.claim"),
    values: ["roles"],
    help: t("applications.connect.claimHelp"),
  },
  {
    label: t("applications.connect.algorithm"),
    values: [application.signatureAlgorithm],
  },
]);
</script>

<template>
  <h3 class="text-16 font-semibold">{{ t("applications.connect.title") }}</h3>
  <p class="mt-2 text-muted">{{ t("applications.connect.description") }}</p>
  <dl class="mt-4 divide-y divide-line border-y border-line">
    <div
      v-for="{ label, values: shown, help, secret } in values"
      :key="label"
      class="grid gap-x-6 py-1.5 max-rail:pt-3 rail:grid-cols-3"
    >
      <dt class="rail:py-2.5">
        <span class="text-muted">{{ label }}</span>
      </dt>
      <dd class="min-w-0 rail:col-span-2">
        <ClientSecret
          v-if="secret"
          :id="application.id"
          :name="textOf(application.name)"
          class="mb-2"
        />
        <CopyValue
          v-for="value in shown"
          :key="value"
          :value="value"
          :label="label"
        />
        <p v-if="help" class="mb-2 text-12 text-muted">{{ help }}</p>
      </dd>
    </div>
    <div class="grid gap-x-6 py-1.5 max-rail:pt-3 rail:grid-cols-3">
      <dt class="text-muted rail:py-2.5">
        {{ t("applications.connect.pkce") }}
      </dt>
      <dd class="py-2.5 rail:col-span-2">
        {{
          application.pkce
            ? t("applications.connect.pkceOn")
            : t("applications.connect.pkceOff")
        }}
      </dd>
    </div>
  </dl>
  <p class="mt-4 flex items-start gap-2">
    <UIcon
      name="i-lucide-triangle-alert"
      class="mt-0.5 size-4 shrink-0 text-warning"
    />
    {{ t("applications.connect.noRole") }}
  </p>
</template>
