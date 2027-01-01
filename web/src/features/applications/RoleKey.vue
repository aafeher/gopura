<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";

import { t } from "../../i18n";

/** The key of a new role. */
defineProps<{
  /** The name of the field in the form, such as "roles[0].key". */
  name: string;
  /** What is wrong with it. */
  error: string | undefined;
  /** The application never gets it: somebody reads it in a task. */
  manual: boolean;
}>();
const key = defineModel<string>({ required: true });
</script>

<template>
  <UFormField
    :name="name"
    :label="t('applications.form.key')"
    :help="
      t(
        manual
          ? 'applications.roles.keyHelpManual'
          : 'applications.roles.keyHelp',
      )
    "
    :error="error"
    class="rail:col-span-2"
  >
    <UInput
      v-model="key"
      data-key
      maxlength="50"
      autocapitalize="off"
      spellcheck="false"
      class="w-full"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
</template>
