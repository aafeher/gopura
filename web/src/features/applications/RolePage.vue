<script setup lang="ts">
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { RequestFailed } from "../../api/client";
import { t, textOf } from "../../i18n";
import AddLanguage from "./AddLanguage.vue";
import ChangeForm from "./ChangeForm.vue";
import {
  newRole,
  roleBody,
  roleSettingsBody,
  roleValuesOf,
  useForm,
  useStored,
  wrongRole,
} from "./form";
import { useLanguages } from "./languages";
import {
  type Application,
  useAddRole,
  useApplication,
  useEditRole,
} from "./queries";
import RoleKey from "./RoleKey.vue";
import RoleSettingsFields from "./RoleSettingsFields.vue";
import TextsFields from "./TextsFields.vue";

/** Adds a role to an application, or changes everything about it but its key. The page beside the list makes a new one for each address. */
defineProps<{ known: Application | undefined }>();

const route = useRoute();
const router = useRouter();
const id = String(route.params["id"]);
/** Empty for a new role. */
const roleId = String(route.params["role"] ?? "");
const { data: application, error: failed, refetch } = useApplication(id);
const stored = computed(() =>
  application.value?.roles.find((one) => one.id === roleId),
);
const ready = computed(() =>
  roleId ? stored.value !== undefined : application.value !== undefined,
);
/** An address with a role that the application does not have. */
const missing = computed(
  () =>
    failed.value ??
    (application.value && !ready.value
      ? new RequestFailed({
          status: 404,
          title: "",
          code: "request.not_found",
        })
      : undefined),
);

const adding = useAddRole(id);
const editing = useEditRole(id, roleId);
const used = roleId ? editing : adding;
const { isLoading: saving, error, reset } = used;

const role = ref(newRole());
const { version, changed } = useStored(
  role,
  () =>
    application.value &&
    stored.value && {
      version: application.value.version,
      values: roleValuesOf(stored.value),
    },
  roleBody,
);
const {
  form,
  wrong,
  general,
  taken,
  forget,
  submit: send,
} = useForm(error, reset, changed);
const { added, languages } = useLanguages(() => [
  role.value.name,
  role.value.description,
]);
const title = computed(() => {
  if (!ready.value || !application.value)
    return roleId ? t("applications.roles.edit") : t("applications.roles.add");
  return stored.value
    ? t("applications.roles.editTitle", { name: textOf(stored.value.name) })
    : t("applications.roles.addTitle", {
        name: textOf(application.value.name),
      });
});

async function submit(): Promise<void> {
  if (saving.value || !ready.value) return;
  const body = roleBody(role.value);
  await send(
    wrongRole(body),
    () =>
      roleId
        ? editing.mutateAsync({
            ...roleSettingsBody(role.value),
            version: version(),
          })
        : adding.mutateAsync(body),
    () =>
      router.replace({
        name: "application",
        params: { id },
        query: route.query,
      }),
    () => t("applications.roles.failed", { name: body.key }),
  );
}
</script>

<template>
  <ChangeForm
    ref="form"
    :title="title"
    :action="
      roleId ? t('applications.edit.save') : t('applications.roles.addAction')
    "
    :ready="ready"
    :missing="missing"
    :general="general"
    :saving="saving"
    @again="refetch()"
    @save="submit"
  >
    <p v-if="stored" class="text-muted rail:col-span-2">
      {{ t("applications.roles.fixedKey", { key: stored.key }) }}
    </p>
    <RoleKey
      v-else
      v-model="role.key"
      :manual="application?.connection === 'manual'"
      name="key"
      :error="
        wrong.has('key')
          ? taken || t('applications.roles.keyInvalid')
          : undefined
      "
    />
    <TextsFields
      v-model:name="role.name"
      v-model:description="role.description"
      :languages="languages"
      :wrong="wrong"
    />
    <div class="rail:col-span-2 empty:hidden">
      <AddLanguage v-model="added" :languages="languages" />
    </div>
    <RoleSettingsFields v-model="role" :wrong="wrong" @moved="forget" />
  </ChangeForm>
</template>
