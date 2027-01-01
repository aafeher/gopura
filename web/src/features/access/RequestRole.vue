<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";
import { computed, nextTick, reactive, ref, watch } from "vue";
import { useRoute } from "vue-router";

import { RequestFailed } from "../../api/client";
import ExcludedBy from "../../components/ExcludedBy.vue";
import LoadFailed from "../../components/LoadFailed.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatDay } from "../../i18n/format";
import { focusTitle } from "../../shell/focus";
import { useShortcuts } from "../../shell/shortcuts";
import { focusMistake, useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import { useAskFor, useCatalog } from "./queries";

/** Asks for one role. The page beside the list makes a new one of these for each. */
const route = useRoute();
const id = String(route.params["id"]);
const { data: catalog, error: missing, refetch } = useCatalog();
const chosen = computed(() => {
  for (const { roles, ...application } of catalog.value?.applications ?? []) {
    const role = roles.find((one) => one.id === id);
    if (role) return { application, role };
  }
  return undefined;
});
/** Whether there is a day left to ask for. Days of the calendar are in order as texts too. */
const longer = computed(
  () =>
    !!chosen.value && chosen.value.role.firstDay <= chosen.value.role.latestDay,
);
const title = computed(() =>
  chosen.value
    ? t("request.roleTitle", {
        application: textOf(chosen.value.application.name),
        role: textOf(chosen.value.role.name),
      })
    : t("request.title"),
);

const { mutateAsync: ask, isLoading: sending, error, reset } = useAskFor();
const form = ref<HTMLFormElement>();
const wanted = reactive({ reason: "", lastDay: "" });
const body = () => ({
  roleId: id,
  reason: wanted.reason.trim(),
  lastDay: wanted.lastDay,
});
const { changed } = useChanges(body);
// The form disappears if the role turns out to be requested already, and then nothing can be lost.
const submission = useSubmission(form, () => !!form.value && changed());
watch(form, (now) => {
  if (!now && document.activeElement === document.body) focusTitle();
});

const mistakes = ref<string[]>([]);
const wrong = computed(
  () =>
    new Set([
      ...mistakes.value,
      ...(error.value instanceof RequestFailed
        ? (error.value.problem.errors ?? [])
        : []
      ).map(({ location }) => location.replace(/^body\./, "")),
    ]),
);
const general = computed(() =>
  error.value && wrong.value.size === 0 ? failureText(error.value) : "",
);

async function submit(): Promise<void> {
  if (sending.value || !chosen.value) return;
  reset();
  const { reason, lastDay } = body();
  const { firstDay, latestDay } = chosen.value.role;
  mistakes.value = [
    ...(reason ? [] : ["reason"]),
    // No day is before every other one.
    ...(lastDay >= firstDay && lastDay <= latestDay ? [] : ["lastDay"]),
  ];
  if (mistakes.value.length > 0) {
    await nextTick();
    focusMistake(form.value);
    return;
  }
  const name = title.value;
  await submission(
    () => ask(body()),
    // The form gives way to what the request waits for.
    focusTitle,
    () => t("request.failed", { name }),
  );
}
useShortcuts([
  {
    keys: ["mod", "Enter"],
    description: () => t("request.send"),
    run: () => {
      if (form.value) void submit();
    },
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
      {{ title }}
    </h2>
    <LoadFailed
      v-if="missing && !catalog"
      class="mt-2"
      :error="missing"
      @again="refetch()"
    />
    <div v-else-if="!catalog" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton class="h-5 w-64" />
      <USkeleton class="h-24 w-full" />
      <USkeleton class="h-10 w-40" />
    </div>
    <p v-else-if="!chosen" class="mt-2 text-muted">{{ t("request.gone") }}</p>
    <template v-else>
      <p
        v-if="textOf(chosen.role.description)"
        class="mt-2 whitespace-pre-line wrap-anywhere"
      >
        {{ textOf(chosen.role.description) }}
      </p>
      <p
        v-if="textOf(chosen.application.description)"
        class="mt-2 whitespace-pre-line text-muted wrap-anywhere"
      >
        {{ textOf(chosen.application.description) }}
      </p>
      <p v-if="chosen.role.heldUntil" class="mt-4 flex items-start gap-2">
        <UIcon
          name="i-lucide-circle-check"
          class="mt-0.5 size-4 shrink-0 text-success"
        />
        <span>
          {{ t("request.held", { day: formatDay(chosen.role.heldUntil) }) }}
          <template
            v-if="!chosen.role.pendingId && !chosen.role.excludedBy.length"
            >{{ longer ? t("request.longer") : t("request.longest") }}</template
          >
        </span>
      </p>
      <ExcludedBy
        v-if="chosen.role.excludedBy.length"
        class="mt-4"
        :roles="chosen.role.excludedBy"
        :text="
          (role) =>
            chosen?.role.pendingId
              ? t('request.excludedPending', { role })
              : t('request.excluded', { role })
        "
      />
      <div
        v-if="chosen.role.pendingId || !longer || chosen.role.excludedBy.length"
        class="mt-4"
      >
        <p v-if="chosen.role.pendingId" class="mb-4 flex items-start gap-2">
          <UIcon
            name="i-lucide-clock"
            class="mt-0.5 size-4 shrink-0 text-warning"
          />
          {{ t("request.pending") }}
        </p>
        <UButton :to="{ name: 'access' }" color="neutral" variant="outline">{{
          t("access.title")
        }}</UButton>
      </div>
      <form
        v-else
        ref="form"
        class="mt-6 space-y-4"
        novalidate
        autocomplete="off"
        @submit.prevent="submit"
      >
        <UFormField
          name="reason"
          :label="t('request.reason')"
          :help="t('request.reasonHelp')"
          :error="wrong.has('reason') && t('request.reasonMissing')"
        >
          <UTextarea
            v-model="wanted.reason"
            :rows="3"
            autoresize
            :maxrows="12"
            maxlength="1000"
            class="w-full"
          />
        </UFormField>
        <UFormField
          name="lastDay"
          :label="t('request.lastDay')"
          :help="
            t('request.lastDayHelp', { day: formatDay(chosen.role.latestDay) })
          "
          :error="
            wrong.has('lastDay') &&
            t('request.lastDayInvalid', {
              first: formatDay(chosen.role.firstDay),
              last: formatDay(chosen.role.latestDay),
            })
          "
        >
          <UInput
            v-model="wanted.lastDay"
            type="date"
            :min="chosen.role.firstDay"
            :max="chosen.role.latestDay"
            class="w-44"
            :ui="{ base: 'font-mono' }"
          />
        </UFormField>
        <p v-if="general" class="text-danger" role="alert">{{ general }}</p>
        <UButton type="submit" :loading="sending">{{
          t("request.send")
        }}</UButton>
      </form>
    </template>
  </section>
</template>
