<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed, reactive, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { failureText, t } from "../../i18n";
import { lookAgain, session } from "../../session";
import { useShortcuts } from "../../shell/shortcuts";
import { useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import { mistakesOf } from "./form";
import PersonField from "./PersonField.vue";
import { type Manager, type Person, useEdit, usePerson } from "./queries";

/** The page beside the list makes a new one of these for each person. */
defineProps<{
  known: Person | undefined;
  canInvite: boolean | undefined;
}>();

const route = useRoute();
const router = useRouter();
const id = String(route.params["id"]);
const { data: person, error: missing, refetch } = usePerson(id);
const { mutateAsync: edit, isLoading: saving, error } = useEdit(id);
const form = ref<HTMLFormElement>();

const wanted = reactive<{
  givenName: string;
  familyName: string;
  email: string;
  manager: Manager | undefined;
}>({ givenName: "", familyName: "", email: "", manager: undefined });
function body() {
  const email = wanted.email.trim();
  return {
    givenName: wanted.givenName.trim(),
    familyName: wanted.familyName.trim(),
    ...(email && { email }),
    ...(wanted.manager && { managerId: wanted.manager.id }),
  };
}
const { changed, begin: beginChanges } = useChanges(body);
const submission = useSubmission(form, changed);
/** What the form began with. If somebody else changes the person now, the portal refuses to overwrite that. */
let version = "";
let begin = "";
watch(
  person,
  (now) => {
    // What the cache knew may be old. What somebody has typed already stays.
    if (!now || (version && JSON.stringify(wanted) !== begin)) return;
    version = now.version;
    wanted.givenName = now.givenName ?? "";
    wanted.familyName = now.familyName ?? "";
    wanted.email = now.email ?? "";
    wanted.manager = now.manager;
    begin = JSON.stringify(wanted);
    beginChanges();
  },
  { immediate: true },
);

const mistakes = computed(() => mistakesOf(error.value));
const general = computed(() =>
  error.value &&
  (mistakes.value.username || Object.keys(mistakes.value).length === 0)
    ? failureText(error.value)
    : "",
);

const detail = computed(() => ({
  name: "person",
  params: { id },
  query: route.query,
}));

async function submit(): Promise<void> {
  if (saving.value || !version) return;
  await submission(
    () => edit({ ...body(), version }),
    () => router.replace(detail.value),
    () =>
      t("people.edit.failed", {
        name: `${wanted.givenName} ${wanted.familyName}`,
      }),
  );
  // The own name is in the navigation too.
  if (
    !error.value &&
    session.value.state === "open" &&
    session.value.personId === id
  )
    void lookAgain();
}

useShortcuts([
  {
    keys: ["mod", "Enter"],
    description: () => t("people.edit.save"),
    run: () => void submit(),
  },
]);
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      tabindex="-1"
      data-title
      class="text-18 font-semibold wrap-anywhere outline-none"
    >
      {{
        person
          ? t("people.edit.title", { name: person.displayName })
          : t("people.edit.action")
      }}
    </h2>
    <div v-if="missing && !person" class="mt-2" role="alert">
      <p class="mb-4 text-danger">{{ failureText(missing) }}</p>
      <UButton color="neutral" variant="outline" @click="refetch()">{{
        t("list.again")
      }}</UButton>
    </div>
    <div v-else-if="!person" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-10 w-full" />
    </div>
    <form
      v-else
      ref="form"
      class="mt-6 grid grid-cols-1 gap-4 rail:grid-cols-2"
      novalidate
      autocomplete="off"
      @submit.prevent="submit"
    >
      <UFormField
        name="givenName"
        :label="t('people.invite.givenName')"
        :error="mistakes.givenName"
      >
        <UInput
          v-model="wanted.givenName"
          maxlength="255"
          spellcheck="false"
          class="w-full"
        />
      </UFormField>
      <UFormField
        name="familyName"
        :label="t('people.invite.familyName')"
        :error="mistakes.familyName"
      >
        <UInput
          v-model="wanted.familyName"
          maxlength="255"
          spellcheck="false"
          class="w-full"
        />
      </UFormField>
      <UFormField
        name="email"
        :label="t('people.email')"
        :help="
          person.status === 'invited'
            ? t('people.edit.emailInvited')
            : t('people.edit.emailHelp')
        "
        :error="mistakes.email"
        class="rail:col-span-2"
      >
        <UInput
          v-model="wanted.email"
          type="email"
          maxlength="255"
          autocapitalize="off"
          spellcheck="false"
          class="w-full"
        />
      </UFormField>
      <UFormField
        name="managerId"
        :label="t('people.manager.title')"
        :error="mistakes.managerId"
        class="rail:col-span-2"
      >
        <PersonField
          v-model="wanted.manager"
          :except="id"
          :nobody="t('people.manager.nobody')"
          :label="(name) => t('people.manager.chosen', { name })"
        />
      </UFormField>
      <p v-if="general" class="text-danger rail:col-span-2" role="alert">
        {{ general }}
      </p>
      <div class="flex flex-wrap gap-2 rail:col-span-2">
        <UButton type="submit" :loading="saving">{{
          t("people.edit.save")
        }}</UButton>
        <UButton :to="detail" color="neutral" variant="ghost">{{
          t("confirm.cancel")
        }}</UButton>
      </div>
    </form>
  </section>
</template>
