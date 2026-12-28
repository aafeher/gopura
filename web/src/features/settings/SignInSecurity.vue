<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed, onMounted, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { t } from "../../i18n";
import { startTask, type Task } from "../../session";
import { takeTask } from "../../storage";

const route = useRoute();
const router = useRouter();

const tasks = computed<
  {
    id: Task;
    title: string;
    description: string;
    action: string;
    done: string;
  }[]
>(() => [
  {
    id: "password",
    title: t("settings.security.password.title"),
    description: t("settings.security.password.description"),
    action: t("settings.security.password.action"),
    done: t("settings.security.password.done"),
  },
  {
    id: "authenticator",
    title: t("settings.security.authenticator.title"),
    description: t("settings.security.authenticator.description"),
    action: t("settings.security.authenticator.action"),
    done: t("settings.security.authenticator.done"),
  },
  {
    id: "passkey",
    title: t("settings.security.passkey.title"),
    description: t("settings.security.passkey.description"),
    action: t("settings.security.passkey.action"),
    done: t("settings.security.passkey.done"),
  },
]);

type Outcome = "done" | "failed" | "unknown";
const colors: Record<Outcome, string> = {
  done: "text-success",
  failed: "text-danger",
  unknown: "text-warning",
};

/** How the task ended from which the person comes back. */
const result = ref<{ task: string; outcome: Outcome }>();
const message = computed(() => {
  switch (result.value?.outcome) {
    case "done":
      return tasks.value.find(({ id }) => id === result.value?.task)?.done;
    case "failed":
      return t("settings.security.failed");
    case "unknown":
      return t("settings.security.unknown");
    default:
      return undefined;
  }
});

function outcomeOf(begun: string | null, task: unknown, outcome: unknown) {
  if (begun === null) return undefined;
  if (outcome === "unknown") return outcome;
  // Another tab can have begun another task since then.
  return begun === task && (outcome === "done" || outcome === "failed")
    ? outcome
    : undefined;
}

onMounted(() => {
  const begun = takeTask();
  const { task, outcome, ...query } = route.query;
  if (task === undefined && outcome === undefined) return;
  // Said once, not again after a reload.
  void router.replace({ query, hash: route.hash });
  const found = outcomeOf(begun, task, outcome);
  if (!begun || !found) return;
  // A screen reader announces only what changes, so the empty place has to be drawn first: the first frame begins before
  // that, the second one after it.
  requestAnimationFrame(() =>
    requestAnimationFrame(() => {
      result.value = { task: begun, outcome: found };
    }),
  );
});
</script>

<template>
  <section
    id="security"
    class="scroll-mt-8 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2 class="mb-2 text-16 font-semibold">
      {{ t("settings.security.title") }}
    </h2>
    <p class="text-muted">{{ t("settings.security.description") }}</p>
    <div role="status">
      <p
        v-if="message"
        class="mt-4 flex items-start gap-2"
        :class="colors[result?.outcome ?? 'done']"
      >
        <UIcon
          :name="
            result?.outcome === 'done'
              ? 'i-lucide-circle-check'
              : 'i-lucide-triangle-alert'
          "
          class="mt-0.5 size-4 shrink-0"
        />
        {{ message }}
      </p>
    </div>
    <ul class="mt-4 divide-y divide-line">
      <li
        v-for="{ id, title, description, action } in tasks"
        :key="id"
        class="flex flex-col items-start gap-3 py-4 last:pb-0 rail:flex-row rail:items-center rail:justify-between rail:gap-6"
      >
        <div>
          <h3 class="font-medium">{{ title }}</h3>
          <p class="text-muted">{{ description }}</p>
        </div>
        <UButton
          color="neutral"
          variant="outline"
          class="shrink-0"
          @click="startTask(id)"
          >{{ action }}</UButton
        >
      </li>
    </ul>
  </section>
</template>
