<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed } from "vue";

import type { components } from "../../api/generated/schema";
import CopyValue from "../../components/CopyValue.vue";
import { t, textOf } from "../../i18n";
import ClientSecret from "./ClientSecret.vue";
import SamlCertificate from "./SamlCertificate.vue";

/** What somebody has to set in the application, so that people can sign in there. */
const { application } = defineProps<{
  application: components["schemas"]["ApplicationDetails"];
}>();

interface Value {
  label: string;
  values: string[];
  help?: string;
  /** What is shown there besides the values. */
  more?: "secret" | "certificate";
}
const saml = computed(() => application.connection === "saml");

const samlValues = computed<Value[]>(() => [
  {
    label: t("applications.connect.metadata"),
    values: [`${application.issuer}/protocol/saml/descriptor`],
    help: t("applications.connect.metadataHelp"),
  },
  {
    label: t("applications.connect.serviceId"),
    values: [application.issuer],
    help: t("applications.connect.serviceIdHelp"),
  },
  {
    label: t("applications.connect.signIn"),
    values: [`${application.issuer}/protocol/saml`],
  },
  {
    label: t("applications.connect.certificate"),
    values: [],
    more: "certificate",
  },
  {
    label: t("applications.form.entityId"),
    values: application.entityId ? [application.entityId] : [],
    help: t("applications.connect.entityIdHelp"),
  },
  {
    label: t("applications.connect.answers"),
    values: application.redirectUris,
    help: t("applications.connect.redirectsHelp"),
  },
  {
    label: t("applications.connect.attribute"),
    values: ["roles"],
    help: t("applications.connect.claimHelp"),
  },
  {
    label: t("applications.connect.attributes"),
    values: ["preferred_username", "email", "given_name", "family_name"],
    help: t("applications.connect.attributesHelp"),
  },
]);

const oidcValues = computed<Value[]>(() => [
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
  { label: t("applications.connect.secret"), values: [], more: "secret" },
  {
    label: t("applications.connect.redirects"),
    values: application.redirectUris,
    help: t("applications.connect.redirectsHelp"),
  },
  ...(application.logoutUrl
    ? [
        {
          label: t("applications.connect.logout"),
          values: [application.logoutUrl],
          help: t("applications.connect.logoutHelp"),
        },
      ]
    : []),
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
  <p class="mt-2 text-muted">
    {{
      t(
        saml
          ? "applications.connect.descriptionSaml"
          : "applications.connect.description",
      )
    }}
  </p>
  <dl class="mt-4 divide-y divide-line border-y border-line">
    <div
      v-for="{ label, values: shown, help, more } in saml
        ? samlValues
        : oidcValues"
      :key="label"
      class="grid gap-x-6 py-1.5 max-rail:pt-3 rail:grid-cols-3"
    >
      <dt class="rail:py-2.5">
        <span class="text-muted">{{ label }}</span>
      </dt>
      <dd class="min-w-0 rail:col-span-2">
        <ClientSecret
          v-if="more === 'secret'"
          :id="application.id"
          :name="textOf(application.name)"
          class="mb-2"
        />
        <SamlCertificate v-else-if="more" :label="label" />
        <CopyValue
          v-for="value in shown"
          :key="value"
          :value="value"
          :label="label"
        />
        <p v-if="help" class="mb-2 text-12 text-muted">{{ help }}</p>
      </dd>
    </div>
    <div
      v-if="!saml"
      class="grid gap-x-6 py-1.5 max-rail:pt-3 rail:grid-cols-3"
    >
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
