<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { t, textOf } from "../../i18n";
import AddLanguage from "./AddLanguage.vue";
import ChangeForm from "./ChangeForm.vue";
import {
  emptySettings,
  newSettings,
  settingsBody,
  settingsOf,
  useForm,
  useStored,
} from "./form";
import { useLanguages } from "./languages";
import { type Application, useApplication, useEdit } from "./queries";
import SettingsFields from "./SettingsFields.vue";

/** The page beside the list makes a new one of these for each application. */
defineProps<{ known: Application | undefined }>();

const route = useRoute();
const router = useRouter();
const id = String(route.params["id"]);
const { data: application, error: missing, refetch } = useApplication(id);
const { mutateAsync: edit, isLoading: saving, error, reset } = useEdit(id);

const settings = ref(newSettings());
const { version, changed } = useStored(
  settings,
  () =>
    application.value && {
      version: application.value.version,
      values: settingsOf(application.value),
    },
  settingsBody,
);
const {
  form,
  wrong,
  general,
  taken,
  submit: send,
} = useForm(error, reset, changed);
const { added, languages } = useLanguages(() => [
  settings.value.name,
  settings.value.description,
]);
const name = computed(() =>
  application.value ? textOf(application.value.name) : "",
);

async function submit(): Promise<void> {
  if (saving.value || !version()) return;
  const body = settingsBody(settings.value);
  await send(
    emptySettings(body, settings.value.connection),
    () => edit({ ...body, version: version() }),
    () =>
      router.replace({
        name: "application",
        params: { id },
        query: route.query,
      }),
    () => t("applications.edit.failed", { name: name.value }),
  );
}
</script>

<template>
  <ChangeForm
    ref="form"
    :title="
      application
        ? t('applications.edit.title', { name })
        : t('applications.edit.action')
    "
    :action="t('applications.edit.save')"
    :ready="application !== undefined"
    :missing="missing"
    :general="general"
    :saving="saving"
    @again="refetch()"
    @save="submit"
  >
    <SettingsFields
      v-model="settings"
      :languages="languages"
      :wrong="wrong"
      :taken="taken"
    >
      <AddLanguage v-model="added" :languages="languages" />
    </SettingsFields>
  </ChangeForm>
</template>
