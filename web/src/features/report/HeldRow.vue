<script setup lang="ts">
import AccessBar from "../../components/AccessBar.vue";
import ItemName from "../../components/ItemName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { t, textOf } from "../../i18n";
import { formatDay } from "../../i18n/format";
import type { Held } from "./queries";
import { reasonTexts } from "./rows";

/** One role that somebody had: until when, who approved it, and who confirmed it last. */
defineProps<{ held: Held; day: string }>();
</script>

<template>
  <div
    class="grid gap-x-6 gap-y-3 rail:grid-cols-3 print:grid-cols-3 print:break-inside-avoid"
  >
    <div class="min-w-0">
      <ItemName :id="held.person.username" :name="held.person.displayName" />
      <p class="mt-1 wrap-anywhere">{{ textOf(held.role.name) }}</p>
      <StatusBadge
        v-if="held.state !== 'active'"
        class="mt-1"
        :status="held.state === 'waits' ? 'settingUp' : 'remains'"
      />
    </div>
    <div class="min-w-0">
      <p class="text-12 text-muted">
        {{ t("report.since", { day: formatDay(held.since) }) }}
      </p>
      <p v-if="held.endedOn" class="wrap-anywhere">
        {{ t("report.ended", { day: formatDay(held.endedOn) }) }}
        <span v-if="held.endReason" class="block text-12 text-muted">{{
          reasonTexts()[held.endReason]
        }}</span>
      </p>
      <AccessBar
        v-else
        :since="held.since"
        :last-day="held.lastDay"
        :today="day"
      />
    </div>
    <dl class="min-w-0 wrap-anywhere">
      <dt class="text-12 text-muted">{{ t("report.approvedBy") }}</dt>
      <dd v-for="(one, index) in held.approvals" :key="index">
        {{
          t("report.decision", {
            name: one.by.displayName,
            day: formatDay(one.on),
          })
        }}
      </dd>
      <dt class="mt-2 text-12 text-muted">{{ t("report.confirmedBy") }}</dt>
      <dd>
        {{
          held.confirmed
            ? t("report.decision", {
                name: held.confirmed.by.displayName,
                day: formatDay(held.confirmed.on),
              })
            : t("report.notConfirmed")
        }}
      </dd>
    </dl>
  </div>
</template>
