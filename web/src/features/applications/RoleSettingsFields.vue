<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import URadioGroup from "@nuxt/ui/components/RadioGroup.vue";
import USwitch from "@nuxt/ui/components/Switch.vue";

import { t } from "../../i18n";
import PersonField from "../people/PersonField.vue";
import type { RoleValues } from "./form";

/** Who decides about a role, who may ask for it, and for how long. */
defineProps<{ wrong: Set<string> }>();
const role = defineModel<RoleValues>({ required: true });
</script>

<template>
  <div class="space-y-4 border-t border-line pt-6 rail:col-span-2">
    <URadioGroup
      v-model="role.approverKind"
      :legend="t('applications.roles.approver')"
      :items="[
        { value: 'manager', label: t('applications.roles.byManager') },
        { value: 'application_owner', label: t('applications.roles.byOwner') },
        { value: 'person', label: t('applications.roles.byPerson') },
      ]"
    />
    <UFormField
      v-if="role.approverKind === 'person'"
      name="approver.personId"
      :label="t('applications.roles.person')"
      :error="
        wrong.has('approver.personId') && t('applications.roles.personInvalid')
      "
    >
      <PersonField
        v-model="role.approver"
        :nobody="t('applications.roles.nobody')"
        :label="(name) => t('applications.roles.personChosen', { name })"
      />
    </UFormField>
    <p class="text-muted">{{ t("applications.roles.approverHelp") }}</p>
  </div>
  <UFormField
    name="maxDays"
    :label="t('applications.roles.maxDays')"
    :help="t('applications.roles.maxDaysHelp')"
    :error="wrong.has('maxDays') && t('applications.roles.maxDaysInvalid')"
    class="rail:col-span-2"
  >
    <UInput
      v-model="role.maxDays"
      inputmode="numeric"
      maxlength="6"
      class="w-32"
      :ui="{ base: 'font-mono' }"
    />
  </UFormField>
  <USwitch
    v-model="role.requestable"
    :label="t('applications.roles.requestable')"
    :description="t('applications.roles.requestableHelp')"
    class="rail:col-span-2"
  />
</template>
