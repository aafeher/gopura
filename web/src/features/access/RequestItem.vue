<script setup lang="ts">
import { computed, nextTick, ref } from "vue";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import RoleName from "../../components/RoleName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatDay, formatTime } from "../../i18n/format";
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

const state = computed(() => {
  const { status, waitsFor, decidedBy, closedAt } = request;
  const time = closedAt ? formatTime(closedAt) : "";
  const name = decidedBy?.displayName ?? "";
  switch (status) {
    case "pending":
      return waitsFor
        ? t("access.request.waitsFor", { name: waitsFor.displayName })
        : t("access.request.waitsForAdministrator");
    case "approved":
      return t("access.request.approved", { name, time });
    case "rejected":
      return t("access.request.rejected", { name, time });
    case "cancelled":
      return t("access.request.cancelled", { time });
  }
  return "";
});
</script>

<template>
  <li ref="item" tabindex="-1" class="space-y-3 p-4 outline-none">
    <div class="flex items-start justify-between gap-3">
      <RoleName :application="request.application" :role="request.role" />
      <StatusBadge :status="request.status" />
    </div>
    <p>{{ state }}</p>
    <p
      v-if="request.comment"
      class="border-s-2 border-line-strong ps-3 whitespace-pre-line wrap-anywhere"
    >
      {{ request.comment }}
    </p>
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
