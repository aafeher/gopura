<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import URadioGroup from "@nuxt/ui/components/RadioGroup.vue";
import USwitch from "@nuxt/ui/components/Switch.vue";
import { nextTick, ref } from "vue";

import { t } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import PersonField from "../people/PersonField.vue";
import { newStep, type RoleValues } from "./form";

/** Who decides about a role, who may ask for it, and for how long. */
defineProps<{ wrong: Set<string> }>();
/** The steps have other places now, so what was wrong with them no longer fits. */
const emit = defineEmits<{ moved: [] }>();
const role = defineModel<RoleValues>({ required: true });

const steps = ref<HTMLElement>();
const keys = new WeakMap<object, number>();
let count = 0;
/** A step keeps its fields when another one goes. */
function keyOf(step: object): number {
  const key = keys.get(step) ?? ++count;
  keys.set(step, key);
  return key;
}
async function addStep(): Promise<void> {
  role.value.steps.push(newStep());
  await nextTick();
  [...(steps.value?.querySelectorAll<HTMLElement>("[role=radiogroup]") ?? [])]
    .at(-1)
    ?.querySelector<HTMLElement>("[role=radio][aria-checked=true]")
    ?.focus();
}
async function removeStep(at: number): Promise<void> {
  role.value.steps.splice(at, 1);
  emit("moved");
  await nextTick();
  steps.value?.querySelector<HTMLElement>("[data-add] button")?.focus();
}
</script>

<template>
  <div ref="steps" class="space-y-4 border-t border-line pt-6 rail:col-span-2">
    <div
      v-for="(step, at) in role.steps"
      :key="keyOf(step)"
      class="space-y-4"
      :class="role.steps.length > 1 && 'rounded-card border border-line p-4'"
    >
      <URadioGroup
        v-model="step.kind"
        :legend="
          role.steps.length > 1
            ? t('applications.roles.stepApprover', {
                number: formatNumber(at + 1),
              })
            : t('applications.roles.approver')
        "
        :items="[
          { value: 'manager', label: t('applications.roles.byManager') },
          {
            value: 'application_owner',
            label: t('applications.roles.byOwner'),
          },
          { value: 'person', label: t('applications.roles.byPerson') },
        ]"
      />
      <UFormField
        v-if="step.kind === 'person'"
        :name="`approvers[${String(at)}].personId`"
        :label="t('applications.roles.person')"
        :error="
          wrong.has(`approvers[${String(at)}].personId`) &&
          t('applications.roles.personInvalid')
        "
      >
        <PersonField
          v-model="step.person"
          :nobody="t('applications.roles.nobody')"
          :label="(name) => t('applications.roles.personChosen', { name })"
        />
      </UFormField>
      <UButton
        v-if="role.steps.length > 1"
        color="neutral"
        variant="ghost"
        icon="i-lucide-trash-2"
        @click="removeStep(at)"
        >{{
          t("applications.roles.removeStep", { number: formatNumber(at + 1) })
        }}</UButton
      >
    </div>
    <div v-if="role.steps.length < 5" data-add>
      <UButton
        color="neutral"
        variant="outline"
        icon="i-lucide-plus"
        @click="addStep"
        >{{ t("applications.roles.anotherStep") }}</UButton
      >
    </div>
    <p class="text-muted">{{ t("applications.roles.approverHelp") }}</p>
    <p v-if="role.steps.length > 1" class="text-muted">
      {{ t("applications.roles.stepsHelp") }}
    </p>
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
  <USwitch
    v-model="role.critical"
    :label="t('applications.roles.critical')"
    :description="t('applications.roles.criticalHelp')"
    class="rail:col-span-2"
  />
</template>
