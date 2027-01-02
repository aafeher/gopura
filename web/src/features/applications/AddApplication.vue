<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import URadioGroup from "@nuxt/ui/components/RadioGroup.vue";
import { computed, nextTick, reactive, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { failureText, plural, t } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { useShortcuts } from "../../shell/shortcuts";
import { useChanges } from "../../shell/unsaved";
import AddLanguage from "./AddLanguage.vue";
import {
  emptySettings,
  newRole,
  newSettings,
  roleBody,
  settingsBody,
  useForm,
  wrongRole,
} from "./form";
import { useLanguages } from "./languages";
import { type Application, useAdd } from "./queries";
import RoleKey from "./RoleKey.vue";
import SettingsFields from "./SettingsFields.vue";
import { rolesOf, templates } from "./templates";
import TextsFields from "./TextsFields.vue";

/** The page beside the list gives it to everything that it shows. */
defineProps<{ known: Application | undefined }>();

const route = useRoute();
const router = useRouter();
const { mutateAsync: add, isLoading: sending, error, reset } = useAdd();

const key = ref("");
const settings = ref(newSettings());
const manual = computed(() => settings.value.connection === "manual");
const maxRoles = 50;
let count = 0;
const another = () => ({ ...newRole(), id: ++count });
const roles = reactive([another()]);
const content = () => ({
  key: key.value.trim().toLowerCase(),
  connection: settings.value.connection,
  ...settingsBody(settings.value),
  roles: roles.map(roleBody),
});
const {
  form,
  element,
  wrong,
  general,
  taken,
  forget,
  submit: send,
} = useForm(error, reset, useChanges(content).changed);
const { added, languages } = useLanguages(() =>
  [settings.value, ...roles].flatMap((one) => [one.name, one.description]),
);

const addRole = ref<HTMLElement>();
async function moreRoles(): Promise<void> {
  roles.push(another());
  await nextTick();
  [...(element.value?.querySelectorAll<HTMLElement>("[data-key]") ?? [])]
    .at(-1)
    ?.focus();
}
const templateError = ref("");
/** What the last template has done, also for people who do not see the new fields. */
const filled = ref("");
/** Adds the roles of a template that are not there yet. What somebody has typed stays. */
async function fill(template: (typeof templates)[number]): Promise<void> {
  templateError.value = "";
  filled.value = "";
  let wanted;
  try {
    wanted = await rolesOf(template.roles, languages.value);
  } catch (failure) {
    templateError.value = failureText(failure);
    return;
  }
  // It was sent in the meantime.
  if (sending.value) return;
  forget();
  const blank = JSON.stringify(roleBody(newRole()));
  const typed = roles.filter(
    (role) => JSON.stringify(roleBody(role)) !== blank,
  );
  const has = new Set(typed.map(({ key }) => key.trim().toLowerCase()));
  const more = wanted
    .filter(({ key }) => !has.has(key))
    .map((role) => ({ ...role, id: ++count }));
  if (typed.length + more.length > maxRoles) {
    templateError.value = t("applications.templates.full", {
      most: formatNumber(maxRoles),
    });
    return;
  }
  if (more.length > 0) roles.splice(0, roles.length, ...typed, ...more);
  filled.value =
    more.length > 0
      ? plural("applications.templates.added", more.length)
      : t("applications.templates.nothing");
}
async function lessRoles(at: number): Promise<void> {
  // It is under way with this role, and its result must still appear.
  if (sending.value) return;
  roles.splice(at, 1);
  // What was wrong belongs to other places now.
  forget();
  await nextTick();
  addRole.value?.querySelector("button")?.focus();
}

async function submit(): Promise<void> {
  if (sending.value) return;
  const body = content();
  await send(
    [
      ...(body.key ? [] : ["key"]),
      ...emptySettings(body, body.connection),
      ...body.roles.flatMap((role, at) =>
        wrongRole(role).map((name) => `roles[${String(at)}].${name}`),
      ),
    ],
    () => add(body),
    ({ id }) => router.replace({ name: "application", params: { id } }),
    () => t("applications.add.failed", { name: body.key }),
  );
}

useShortcuts([
  {
    keys: ["mod", "Enter"],
    description: () => t("applications.add.action"),
    run: () => void submit(),
  },
]);
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2 tabindex="-1" data-title class="text-18 font-semibold outline-none">
      {{ t("applications.add.title") }}
    </h2>
    <p class="mt-2 text-muted">{{ t("applications.add.description") }}</p>
    <form
      ref="form"
      class="mt-6 grid grid-cols-1 gap-4 rail:grid-cols-2"
      novalidate
      autocomplete="off"
      @submit.prevent="submit"
    >
      <div class="rail:col-span-2">
        <URadioGroup
          v-model="settings.connection"
          :legend="t('applications.connection.title')"
          :items="[
            { value: 'oidc', label: t('applications.connection.oidc') },
            { value: 'saml', label: t('applications.connection.saml') },
            { value: 'manual', label: t('applications.connection.manual') },
          ]"
        />
        <p class="mt-2 text-12 text-muted">
          {{ t("applications.connection.help") }}
        </p>
      </div>
      <UFormField
        name="key"
        :label="t('applications.form.key')"
        :help="
          t(
            settings.connection === 'oidc'
              ? 'applications.add.keyHelp'
              : 'applications.add.keyHelpManual',
          )
        "
        :error="wrong.has('key') && (taken || t('applications.add.keyInvalid'))"
        class="rail:col-span-2"
      >
        <UInput
          v-model="key"
          maxlength="50"
          autocapitalize="off"
          spellcheck="false"
          class="w-full"
          :ui="{ base: 'font-mono' }"
        />
      </UFormField>
      <SettingsFields
        v-model="settings"
        :languages="languages"
        :wrong="wrong"
        :taken="taken"
      >
        <AddLanguage v-model="added" :languages="languages" />
      </SettingsFields>
      <div class="border-t border-line pt-6 rail:col-span-2">
        <h3 class="text-16 font-semibold">
          {{ t("applications.roles.title") }}
        </h3>
        <p class="mt-2 text-muted">{{ t("applications.roles.description") }}</p>
        <p class="mt-2 text-muted">{{ t("applications.roles.later") }}</p>
        <div
          role="group"
          :aria-label="t('applications.templates.title')"
          class="mt-4"
        >
          <p aria-hidden="true" class="mb-2 font-medium">
            {{ t("applications.templates.title") }}
          </p>
          <div class="flex flex-wrap gap-2">
            <UButton
              v-for="template in templates"
              :key="template.called"
              color="neutral"
              variant="outline"
              icon="i-lucide-plus"
              :disabled="sending"
              @click="fill(template)"
              >{{ t(template.called) }}</UButton
            >
          </div>
          <p class="mt-2 text-12 text-muted">
            {{ t("applications.templates.help") }}
          </p>
          <p role="status" class="mt-2">{{ filled }}</p>
          <p v-if="templateError" class="mt-2 text-danger" role="alert">
            {{ templateError }}
          </p>
        </div>
      </div>
      <fieldset
        v-for="(role, at) in roles"
        :key="role.id"
        class="grid grid-cols-1 gap-4 rounded-card border border-line p-4 rail:col-span-2 rail:grid-cols-2"
      >
        <legend class="px-1 font-medium">
          {{ t("applications.roles.number", { number: formatNumber(at + 1) }) }}
        </legend>
        <RoleKey
          v-model="role.key"
          :manual="manual"
          :name="`roles[${String(at)}].key`"
          :error="
            wrong.has(`roles[${String(at)}].key`)
              ? t('applications.roles.keyInvalid')
              : undefined
          "
        />
        <TextsFields
          v-model:name="role.name"
          v-model:description="role.description"
          :path="`roles[${String(at)}].`"
          :languages="languages"
          :wrong="wrong"
        />
        <p v-if="role.critical" class="text-muted rail:col-span-2">
          {{ t("applications.templates.critical") }}
        </p>
        <div v-if="roles.length > 1" class="rail:col-span-2">
          <UButton
            color="neutral"
            variant="ghost"
            icon="i-lucide-trash-2"
            :disabled="sending"
            @click="lessRoles(at)"
            >{{
              t("applications.roles.remove", { number: formatNumber(at + 1) })
            }}</UButton
          >
        </div>
      </fieldset>
      <div ref="addRole" class="flex flex-wrap gap-2 rail:col-span-2">
        <UButton
          v-if="roles.length < maxRoles"
          color="neutral"
          variant="outline"
          icon="i-lucide-plus"
          @click="moreRoles"
          >{{ t("applications.roles.another") }}</UButton
        >
      </div>
      <p v-if="general" class="text-danger rail:col-span-2" role="alert">
        {{ general }}
      </p>
      <div
        class="flex flex-wrap gap-2 border-t border-line pt-6 rail:col-span-2"
      >
        <UButton type="submit" :loading="sending">{{
          t("applications.add.action")
        }}</UButton>
        <UButton
          :to="{ name: 'applications', query: route.query }"
          color="neutral"
          variant="ghost"
          >{{ t("confirm.cancel") }}</UButton
        >
      </div>
    </form>
  </section>
</template>
