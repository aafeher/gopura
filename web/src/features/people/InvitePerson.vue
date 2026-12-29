<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import { useToast } from "@nuxt/ui/composables/useToast";
import { computed, nextTick, onBeforeUnmount, reactive, ref } from "vue";
import { useRouter } from "vue-router";

import { RequestFailed } from "../../api/client";
import { failureText, t } from "../../i18n";
import { useShortcuts } from "../../shell/shortcuts";
import { type Person, useInvite } from "./queries";

defineProps<{
  known: Person | undefined;
  canInvite: boolean | undefined;
}>();

const router = useRouter();
const form = ref<HTMLFormElement>();
const { mutateAsync: invite, isLoading: sending, error } = useInvite();

// Sending can take a while, and nobody has to wait here.
let left = false;
onBeforeUnmount(() => {
  left = true;
});
const toast = useToast();

const person = reactive({
  givenName: "",
  familyName: "",
  username: "",
  email: "",
});
type Field = keyof typeof person;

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

/** The API knows the rules. Here is what to do about each of them. */
const mistakes = computed<Partial<Record<Field, string>>>(() => {
  if (!(error.value instanceof RequestFailed)) return {};
  const { problem } = error.value;
  if (problem.code === "person.username_taken")
    return { username: failureText(error.value) };
  if (problem.code === "person.email_taken")
    return { email: failureText(error.value) };
  const texts: Record<Field, string> = {
    givenName: t("people.invite.nameInvalid"),
    familyName: t("people.invite.nameInvalid"),
    username: t("people.invite.usernameInvalid"),
    email: t("people.invite.emailInvalid"),
  };
  return Object.fromEntries(
    (Object.keys(texts) as Field[])
      .filter((name) =>
        problem.errors?.some(({ location }) => location === `body.${name}`),
      )
      .map((name) => [name, texts[name]]),
  );
});
const general = computed(() =>
  error.value && Object.keys(mistakes.value).length === 0
    ? failureText(error.value)
    : "",
);

async function submit(): Promise<void> {
  if (sending.value) return;
  try {
    const { id } = await invite({
      givenName: person.givenName.trim(),
      familyName: person.familyName.trim(),
      username: person.username.trim().toLowerCase(),
      email: person.email.trim(),
    });
    if (!left) await router.replace({ name: "person", params: { id } });
  } catch (failure) {
    if (left) {
      toast.add({
        title: t("people.invite.failed", {
          name: `${person.givenName} ${person.familyName}`,
        }),
        description: failureText(failure),
        color: "error",
        duration: 0, // Until it is closed: nothing else says it.
        icon: "i-lucide-circle-alert",
      });
      return;
    }
    // The form shows what was wrong. The first field with a mistake gets the focus.
    await nextTick();
    form.value?.querySelector<HTMLElement>("input[aria-invalid=true]")?.focus();
  }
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
