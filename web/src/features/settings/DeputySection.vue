<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { nextTick, useTemplateRef } from "vue";

import LoadFailed from "../../components/LoadFailed.vue";
import { failureText, t } from "../../i18n";
import { formatDay } from "../../i18n/format";
import { proveAndReturn } from "../../session";
import DeputyForm from "./DeputyForm.vue";
import { useDeputy, useEndDeputy } from "./queries";

/** Who decides in the place of the person while they are away. */
const { data, error, refetch } = useDeputy();
const { mutateAsync: end, isLoading: ending, error: problem } = useEndDeputy();

const title = useTemplateRef<HTMLElement>("title");
/** What had the focus gives way to the new state, which a screen reader reads from here on. */
async function changed(): Promise<void> {
  await nextTick();
  title.value?.focus();
}
async function endIt(): Promise<void> {
  if (ending.value) return;
  try {
    await end();
  } catch {
    return; // The page says why.
  }
  await changed();
}
</script>

<template>
  <section
    id="deputy"
    class="scroll-mt-8 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      ref="title"
      tabindex="-1"
      class="mb-2 text-16 font-semibold outline-none"
    >
      {{ t("settings.deputy.title") }}
    </h2>
    <p class="text-muted">{{ t("settings.deputy.description") }}</p>
    <LoadFailed
      v-if="error && !data"
      class="mt-4"
      :error="error"
      @again="refetch()"
    />
    <USkeleton v-else-if="!data" aria-hidden="true" class="mt-4 h-10 w-64" />
    <template v-else-if="data.deputy">
      <p
        class="mt-4 flex items-start gap-2 wrap-anywhere"
        :class="!data.deputy.active && 'text-warning'"
      >
        <UIcon
          :name="data.deputy.active ? 'i-lucide-user-check' : 'i-lucide-user-x'"
          class="mt-0.5 size-4 shrink-0"
        />
        {{
          data.deputy.active
            ? t("settings.deputy.current", {
                name: data.deputy.displayName,
                first: formatDay(data.deputy.firstDay),
                last: formatDay(data.deputy.lastDay),
              })
            : t("settings.deputy.gone", { name: data.deputy.displayName })
        }}
      </p>
      <p v-if="problem" class="mt-4 text-danger" role="alert">
        {{ failureText(problem) }}
      </p>
      <UButton
        class="mt-4"
        color="neutral"
        variant="outline"
        :loading="ending"
        @click="endIt"
        >{{ t("settings.deputy.end") }}</UButton
      >
    </template>
    <template v-else-if="data.signInAgain">
      <p class="mt-4">{{ t("settings.deputy.signInAgain") }}</p>
      <UButton class="mt-4" @click="proveAndReturn('#deputy')">{{
        t("approvals.signInAgain")
      }}</UButton>
    </template>
    <DeputyForm
      v-else
      :today="data.today"
      :latest-day="data.latestDay"
      @chosen="changed"
    />
  </section>
</template>
