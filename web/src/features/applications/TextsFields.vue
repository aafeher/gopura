<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";

import { defaultLanguage, t } from "../../i18n";
import { languageName } from "../../i18n/format";

/** The name and the description of an application or a role, in every language of the form. */
const { path = "" } = defineProps<{
  languages: string[];
  /** Where these fields are in the form, such as "roles[0].". */
  path?: string;
  wrong: Set<string>;
}>();
const name = defineModel<Record<string, string>>("name", { required: true });
const description = defineModel<Record<string, string>>("description", {
  required: true,
});
</script>

<template>
  <UFormField
    v-for="tag in languages"
    :key="`name-${tag}`"
    :name="`${path}name.${tag}`"
    :label="t('applications.form.name', { language: languageName(tag) })"
    :error="
      tag === defaultLanguage() &&
      wrong.has(`${path}name`) &&
      t('applications.form.nameMissing')
    "
    :class="{ 'rail:col-span-2': languages.length === 1 }"
  >
    <UInput
      v-model="name[tag]"
      :lang="tag"
      :data-name="tag"
      maxlength="100"
      class="w-full"
    />
  </UFormField>
  <UFormField
    v-for="tag in languages"
    :key="`description-${tag}`"
    :name="`${path}description.${tag}`"
    :label="t('applications.form.description', { language: languageName(tag) })"
    :error="
      tag === defaultLanguage() &&
      wrong.has(`${path}description`) &&
      t('applications.form.descriptionMissing')
    "
    :class="{ 'rail:col-span-2': languages.length === 1 }"
  >
    <UTextarea
      v-model="description[tag]"
      :lang="tag"
      :rows="2"
      autoresize
      maxlength="1000"
      class="w-full"
    />
  </UFormField>
</template>
