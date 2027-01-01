<script setup lang="ts">
import { computed, nextTick, ref } from "vue";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import DecisionList from "../../components/DecisionList.vue";
import RoleName from "../../components/RoleName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatDay, formatNumber, formatTime } from "../../i18n/format";
import { type AccessRequest, useTakeBack } from "./queries";

/** What somebody has asked for, and what has become of it. */
const { request } = defineProps<{ request: AccessRequest }>();
const {
  mutateAsync: takeBack,
  isLoading: running,
  error,
  reset,
} = useTakeBack(request.id);

const item = ref<HTMLElement>();
const focus = () => item.value?.focus();
defineExpose({ focus });
/** The question stays until somebody closes it, although the request may be closed by then. */
const asking = ref(false);
function ask(): void {
  reset();
  asking.value = true;
}
function closed(): void {
  asking.value = false;
  // Then the button is gone.
  if (request.status !== "pending") void nextTick(focus);
}

/** What is still to come. A decision speaks for itself. */
const state = computed(() => {
  const { status, waitsFor, closedAt, step, steps } = request;
  if (status === "cancelled")
    return t("access.request.cancelled", {
      time: closedAt ? formatTime(closedAt) : "",
    });
  if (status !== "pending") return "";
  const waits = waitsFor
    ? t("access.request.waitsFor", { name: waitsFor.displayName })
    : t("access.request.waitsForAdministrator");
  return steps > 1
    ? t("access.request.step", {
        step: formatNumber(step),
        steps: formatNumber(steps),
        state: waits,
      })
    : waits;
});
</script>

<template>
  <li ref="item" tabindex="-1" class="space-y-3 p-4 outline-none">
    <div class="flex items-start justify-between gap-3">
      <RoleName :application="request.application" :role="request.role" />
      <StatusBadge :status="request.status" />
    </div>
    <DecisionList
      v-if="request.decisions.length > 0"
      :decisions="request.decisions"
    />
    <p v-if="state">{{ state }}</p>
    <p v-if="request.passedOn">{{ t("access.request.passedOn") }}</p>
    <dl class="grid gap-x-6 gap-y-1 text-muted rail:grid-cols-5">
      <dt>{{ t("request.lastDay") }}</dt>
      <dd class="rail:col-span-4 text-fg-secondary">
        {{ formatDay(request.lastDay) }}
      </dd>
      <dt>{{ t("request.reason") }}</dt>
      <dd
        class="rail:col-span-4 whitespace-pre-line text-fg-secondary wrap-anywhere"
      >
        {{ request.reason }}
      </dd>
    </dl>
    <ConfirmedButton
      v-if="asking || request.status === 'pending'"
      :title="
        t('access.takeBack.title', {
          application: textOf(request.application.name),
          role: textOf(request.role.name),
        })
      "
      :description="t('access.takeBack.description')"
      :action="t('access.takeBack.action')"
      destructive
      :run="takeBack"
      :running="running"
      :problem="error ? failureText(error) : ''"
      @asked="ask"
      @closed="closed"
    />
  </li>
</template>
