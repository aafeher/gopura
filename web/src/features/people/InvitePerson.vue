<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import { computed, reactive, ref } from "vue";
import { useRouter } from "vue-router";

import { failureText, t } from "../../i18n";
import { useShortcuts } from "../../shell/shortcuts";
import { useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import { mistakesOf } from "./form";
import { type Person, useInvite } from "./queries";

defineProps<{
  known: Person | undefined;
  canInvite: boolean | undefined;
}>();

const router = useRouter();
const form = ref<HTMLFormElement>();
const { mutateAsync: invite, isLoading: sending, error } = useInvite();

const person = reactive({
  givenName: "",
  familyName: "",
  username: "",
  email: "",
});
type Field = keyof typeof person;
const body = () => ({
  givenName: person.givenName.trim(),
  familyName: person.familyName.trim(),
  username: person.username.trim().toLowerCase(),
  email: person.email.trim(),
});
const submission = useSubmission(form, useChanges(body).changed);

const fields = computed<
  { name: Field; label: string; help?: string; type: string; mono?: true }[]
>(() => [
  { name: "givenName", label: t("people.invite.givenName"), type: "text" },
  { name: "familyName", label: t("people.invite.familyName"), type: "text" },
  { name: "email", label: t("people.invite.email"), type: "email" },
  {
    name: "username",
    label: t("people.invite.username"),
    help: t("people.invite.usernameHelp"),
    type: "text",
    mono: true,
  },
]);

const mistakes = computed(() => mistakesOf(error.value));
const general = computed(() =>
  error.value && Object.keys(mistakes.value).length === 0
    ? failureText(error.value)
    : "",
);

async function submit(): Promise<void> {
  if (sending.value) return;
  await submission(
    () => invite(body()),
    ({ id }) => router.replace({ name: "person", params: { id } }),
    () =>
      t("people.invite.failed", {
        name: `${person.givenName} ${person.familyName}`,
      }),
  );
}

useShortcuts([
  {
    keys: ["mod", "Enter"],
    description: () => t("people.invite.action"),
    run: () => void submit(),
  },
]);
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2 tabindex="-1" data-title class="text-18 font-semibold outline-none">
      {{ t("people.invite.title") }}
    </h2>
    <p v-if="canInvite === false" class="mt-2 text-muted">
      {{ t("people.noMail") }}
    </p>
    <template v-else>
      <p class="mt-2 text-muted">{{ t("people.invite.description") }}</p>
      <form
        ref="form"
        class="mt-6 grid gap-4 rail:grid-cols-2"
        novalidate
        autocomplete="off"
        @submit.prevent="submit"
      >
        <UFormField
          v-for="{ name, label, help, type, mono } in fields"
          :key="name"
          :name="name"
          :label="label"
          :help="help"
          :error="mistakes[name]"
          :class="{ 'rail:col-span-2': type === 'email' || mono }"
        >
          <UInput
            v-model="person[name]"
            :type="type"
            maxlength="255"
            autocapitalize="off"
            spellcheck="false"
            class="w-full"
            :ui="{ base: mono && 'font-mono' }"
          />
        </UFormField>
        <p v-if="general" class="text-danger rail:col-span-2" role="alert">
          {{ general }}
        </p>
        <div class="rail:col-span-2">
          <UButton type="submit" :loading="sending">{{
            t("people.invite.action")
          }}</UButton>
        </div>
      </form>
    </template>
  </section>
</template>
