<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import USelectMenu from "@nuxt/ui/components/SelectMenu.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";
import { computed, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import LoadFailed from "../../components/LoadFailed.vue";
import { t, textOf } from "../../i18n";
import { textOrder } from "../../i18n/format";
import { useChanges } from "../../shell/unsaved";
import ChangeForm from "./ChangeForm.vue";
import { useForm } from "./form";
import {
  type Application,
  useAddExclusion,
  useApplication,
  useApplications,
  useRolesOf,
} from "./queries";

/** Says that nobody may have a role of this application together with another one. */
defineProps<{ known: Application | undefined }>();

interface Choice {
  id: string;
  label: string;
}

const route = useRoute();
const router = useRouter();
const id = String(route.params["id"]);
const { data: application, error: failed, refetch } = useApplication(id);
const {
  data: all,
  isLoading: loadingAll,
  error: noApplications,
  refetch: loadAll,
} = useApplications();
const {
  mutateAsync: add,
  isLoading: saving,
  error,
  reset,
} = useAddExclusion(id);

const roleId = ref("");
/** At first it is this application: two of its own roles are the usual case. */
const otherId = ref(id);
const otherRoleId = ref("");
const reason = ref("");
const body = () => ({
  roleId: roleId.value,
  otherRoleId: otherRoleId.value,
  reason: reason.value.trim(),
});
const { changed } = useChanges(() => ({ ...body(), other: otherId.value }));
const { form, wrong, general, submit: send } = useForm(error, reset, changed);

const choiceOf = ({
  id,
  name,
}: {
  id: string;
  name: Record<string, string>;
}): Choice => ({ id, label: textOf(name) });
const roles = computed(() => application.value?.roles.map(choiceOf) ?? []);
const applications = computed(() => {
  const order = textOrder();
  return (all.value?.applications ?? [])
    .map(choiceOf)
    .toSorted((a, b) => order(a.label, b.label));
});
const {
  data: other,
  isLoading: loadingRoles,
  error: noRoles,
  refetch: loadRoles,
} = useRolesOf(() => otherId.value);
const otherRoles = computed(
  () =>
    other.value?.roles
      .filter((role) => role.id !== roleId.value)
      .map(choiceOf) ?? [],
);
watch(otherId, () => (otherRoleId.value = ""));
watch(roleId, (now) => {
  if (now === otherRoleId.value) otherRoleId.value = "";
});

/** Says what a field is for and what it holds: its button shows only the second. */
const labelled = (label: string, choices: Choice[], chosen: string) =>
  `${label}: ${choices.find((one) => one.id === chosen)?.label ?? t("applications.exclusions.nothing")}`;

async function submit(): Promise<void> {
  if (saving.value || !application.value) return;
  const wanted = body();
  await send(
    Object.entries(wanted)
      .filter(([, value]) => !value)
      .map(([name]) => name),
    () => add(wanted),
    () =>
      router.replace({
        name: "application",
        params: { id },
        query: route.query,
      }),
    () => t("applications.exclusions.failed"),
  );
}
</script>

<template>
  <ChangeForm
    ref="form"
    :title="t('applications.exclusions.addTitle')"
    :action="t('applications.exclusions.addAction')"
    :ready="!!application"
    :missing="failed"
    :general="general"
    :saving="saving"
    @again="refetch()"
    @save="submit"
  >
    <p class="text-muted rail:col-span-2">
      {{ t("applications.exclusions.addHelp") }}
    </p>
    <UFormField
      name="roleId"
      :label="t('applications.exclusions.role')"
      :error="wrong.has('roleId') && t('applications.exclusions.roleMissing')"
      class="rail:col-span-2"
    >
      <USelectMenu
        v-model="roleId"
        :items="roles"
        value-key="id"
        :placeholder="t('applications.exclusions.nothing')"
        :aria-label="labelled(t('applications.exclusions.role'), roles, roleId)"
        :search-input="{ placeholder: t('applications.exclusions.search') }"
        class="w-full"
      >
        <template #empty>{{ t("applications.exclusions.empty") }}</template>
      </USelectMenu>
    </UFormField>
    <UFormField :label="t('applications.exclusions.otherApplication')">
      <USelectMenu
        v-model="otherId"
        :items="applications"
        value-key="id"
        :loading="loadingAll"
        :aria-label="
          labelled(
            t('applications.exclusions.otherApplication'),
            applications,
            otherId,
          )
        "
        :search-input="{ placeholder: t('applications.exclusions.search') }"
        class="w-full"
      >
        <template #empty>{{ t("applications.exclusions.empty") }}</template>
      </USelectMenu>
    </UFormField>
    <UFormField
      name="otherRoleId"
      :label="t('applications.exclusions.otherRole')"
      :error="
        wrong.has('otherRoleId') && t('applications.exclusions.roleMissing')
      "
    >
      <USelectMenu
        v-model="otherRoleId"
        :items="otherRoles"
        value-key="id"
        :loading="loadingRoles"
        :placeholder="t('applications.exclusions.nothing')"
        :aria-label="
          labelled(
            t('applications.exclusions.otherRole'),
            otherRoles,
            otherRoleId,
          )
        "
        :search-input="{ placeholder: t('applications.exclusions.search') }"
        class="w-full"
      >
        <template #empty>{{ t("applications.exclusions.empty") }}</template>
      </USelectMenu>
    </UFormField>
    <LoadFailed
      v-if="noApplications ?? noRoles"
      class="rail:col-span-2"
      :error="noApplications ?? noRoles"
      @again="noApplications ? loadAll() : loadRoles()"
    />
    <UFormField
      name="reason"
      :label="t('applications.exclusions.reason')"
      :help="t('applications.exclusions.reasonHelp')"
      :error="wrong.has('reason') && t('applications.exclusions.reasonMissing')"
      class="rail:col-span-2"
    >
      <UTextarea
        v-model="reason"
        :rows="3"
        autoresize
        :maxrows="12"
        maxlength="1000"
        class="w-full"
      />
    </UFormField>
  </ChangeForm>
</template>
