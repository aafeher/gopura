<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import URadioGroup from "@nuxt/ui/components/RadioGroup.vue";
import USwitch from "@nuxt/ui/components/Switch.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";

import { plural, t } from "../../i18n";
import PersonField from "../people/PersonField.vue";
import type { Settings } from "./form";
import TextsFields from "./TextsFields.vue";

/** Everything about an application but its key and its roles. */
defineProps<{
  languages: string[];
  wrong: Set<string>;
  /** What to say if another application has the entity ID. */
  taken: string;
}>();
const settings = defineModel<Settings>({ required: true });
defineSlots<{
  /** After the texts. */
  default?: () => unknown;
}>();
/** How every address begins. */
const scheme = "https://";
/** Whoever needs these has chosen something else than usual before. */
const old =
  !settings.value.pkce || settings.value.signatureAlgorithm !== "ES256";
</script>

<template>
  <TextsFields
    v-model:name="settings.name"
    v-model:description="settings.description"
    :languages="languages"
    :wrong="wrong"
  />
  <div v-if="$slots.default" class="rail:col-span-2 empty:hidden">
    <slot />
  </div>
  <UFormField
    name="url"
    :label="t('applications.address')"
    :help="t('applications.form.addressHelp')"
    :error="wrong.has('url') && t('applications.form.addressInvalid')"
    class="rail:col-span-2"
  >
    <UInput
      v-model="settings.url"
      type="url"
      :placeholder="scheme"
      class="w-full"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
  <UFormField
    v-if="settings.connection === 'saml'"
    name="entityId"
    :label="t('applications.form.entityId')"
    :help="t('applications.form.entityIdHelp')"
    :error="
      wrong.has('entityId') && (taken || t('applications.form.entityIdInvalid'))
    "
    class="rail:col-span-2"
  >
    <UInput
      v-model="settings.entityId"
      maxlength="255"
      autocapitalize="off"
      spellcheck="false"
      class="w-full"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
  <UFormField
    v-if="settings.connection !== 'manual'"
    name="redirectUris"
    :label="
      t(
        settings.connection === 'saml'
          ? 'applications.form.answers'
          : 'applications.form.redirects',
      )
    "
    :help="
      t(
        settings.connection === 'saml'
          ? 'applications.form.answersHelp'
          : 'applications.form.redirectsHelp',
      )
    "
    :error="
      wrong.has('redirectUris') && t('applications.form.redirectsInvalid')
    "
    class="rail:col-span-2"
  >
    <UTextarea
      v-model="settings.redirects"
      :rows="2"
      autoresize
      autocapitalize="off"
      spellcheck="false"
      :placeholder="scheme"
      class="w-full"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
  <UFormField
    v-if="settings.connection === 'oidc'"
    name="logoutUrl"
    :label="t('applications.form.logout')"
    :help="t('applications.form.logoutHelp')"
    :error="wrong.has('logoutUrl') && t('applications.form.logoutInvalid')"
    class="rail:col-span-2"
  >
    <UInput
      v-model="settings.logoutUrl"
      type="url"
      :placeholder="scheme"
      class="w-full"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
  <UFormField
    name="ownerId"
    :label="t('applications.owner')"
    :help="t('applications.form.ownerHelp')"
    :error="wrong.has('ownerId') && t('applications.form.ownerInvalid')"
    class="rail:col-span-2"
  >
    <PersonField
      v-model="settings.owner"
      :nobody="t('applications.nobody')"
      :label="(name) => t('applications.form.ownerChosen', { name })"
    />
  </UFormField>
  <URadioGroup
    v-model="settings.reviewMonths"
    :legend="t('reviews.schedule.title')"
    :items="[
      { value: 3, label: plural('reviews.schedule.months', 3) },
      { value: 6, label: plural('reviews.schedule.months', 6) },
      { value: 12, label: plural('reviews.schedule.months', 12) },
      { value: 0, label: t('reviews.schedule.never') },
    ]"
    class="rail:col-span-2"
  />
  <p class="-mt-2 text-12 text-muted rail:col-span-2">
    {{ t("reviews.schedule.help") }}
  </p>
  <details
    v-if="settings.connection === 'oidc'"
    :open="old"
    class="rail:col-span-2"
  >
    <summary class="min-h-10 cursor-pointer py-2.5 font-medium">
      {{ t("applications.form.old") }}
    </summary>
    <div class="space-y-4 pt-2">
      <USwitch
        v-model="settings.pkce"
        :label="t('applications.form.pkce')"
        :description="t('applications.form.pkceHelp')"
      />
      <URadioGroup
        v-model="settings.signatureAlgorithm"
        :legend="t('applications.connect.algorithm')"
        :items="[
          { value: 'ES256', label: t('applications.form.es256') },
          { value: 'RS256', label: t('applications.form.rs256') },
        ]"
      />
    </div>
  </details>
</template>
