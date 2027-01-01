<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed } from "vue";

import CopyValue from "../../components/CopyValue.vue";
import LoadFailed from "../../components/LoadFailed.vue";
import LoadingRows from "../../components/LoadingRows.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { plural, t } from "../../i18n";
import { formatMoment, formatNumber, formatTime } from "../../i18n/format";
import PageTitle from "../../shell/PageTitle.vue";
import DifferenceList from "./DifferenceList.vue";
import { type Check, useDifferences, useStatus } from "./queries";
import { fixOf } from "./texts";

/** What the checks of the installation have found, the bad news first. */
const { data, error, asyncStatus, refetch } = useStatus();
const { refetch: differencesAgain } = useDifferences();
function again(): void {
  void refetch();
  void differencesAgain();
}

// The one of the guide, see "Find out what is wrong" in docs/operations.md.
const command = "docker compose run --rm --no-deps gopura doctor";

const order: Check["state"][] = ["problem", "warning", "ok"];
const checks = computed(() =>
  data.value?.checks
    .map((check) => ({
      ...check,
      text: t(`health.${check.code}.text`, {
        date: check.at ? formatTime(check.at) : "",
        count: formatNumber(check.count ?? 0),
      }),
      fix: fixOf(check.code),
    }))
    .sort((a, b) => order.indexOf(a.state) - order.indexOf(b.state)),
);
const summary = computed(() => {
  const count = (state: Check["state"]) =>
    checks.value?.filter((check) => check.state === state).length ?? 0;
  if (count("problem")) return plural("status.problems", count("problem"));
  return t(count("warning") ? "status.warnings" : "status.allWell");
});
</script>

<template>
  <div class="flex max-w-240 flex-wrap items-center justify-between gap-2">
    <PageTitle :text="t('status.title')" />
    <UButton
      color="neutral"
      variant="outline"
      icon="i-lucide-refresh-cw"
      :aria-busy="asyncStatus === 'loading'"
      :ui="{
        leadingIcon:
          asyncStatus === 'loading' ? 'motion-safe:animate-spin' : '',
      }"
      @click="again()"
      >{{ t("status.again") }}</UButton
    >
  </div>
  <p class="mt-2 text-muted">{{ t("status.description") }}</p>
  <div class="mt-6 max-w-240" :aria-busy="!data && !error">
    <LoadFailed v-if="error" :error="error" @again="refetch()" />
    <LoadingRows v-else-if="!data" />
    <template v-else>
      <div role="status">
        <h2 class="text-16 font-semibold">{{ summary }}</h2>
        <p class="text-12 text-muted">
          {{ t("status.checkedAt", { time: formatMoment(data.checkedAt) }) }}
        </p>
      </div>
      <DifferenceList />
      <ul
        class="mt-4 divide-y divide-line rounded-card border border-line bg-surface"
      >
        <li
          v-for="{ check, code, state, text, fix } in checks"
          :key="code"
          class="p-4"
        >
          <div class="flex items-start justify-between gap-4">
            <h3 class="font-medium">{{ t(`health.${check}.title`) }}</h3>
            <StatusBadge :status="state" />
          </div>
          <p class="mt-1 text-muted wrap-anywhere">{{ text }}</p>
          <template v-if="fix">
            <h4 class="mt-3 text-12 text-muted">{{ t("status.fix") }}</h4>
            <p class="wrap-anywhere">{{ fix }}</p>
          </template>
        </li>
      </ul>
      <template v-if="checks?.some(({ state }) => state === 'problem')">
        <p class="mt-6 text-muted">{{ t("status.reason") }}</p>
        <CopyValue :value="command" :label="t('status.command')" />
      </template>
    </template>
  </div>
</template>
