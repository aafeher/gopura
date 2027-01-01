<script setup lang="ts">
import UBadge from "@nuxt/ui/components/Badge.vue";
import { computed } from "vue";

import type { components } from "../api/generated/schema";
import { t } from "../i18n";

type Status =
  | components["schemas"]["Person"]["status"]
  | components["schemas"]["Application"]["status"]
  | components["schemas"]["AccessRequest"]["status"]
  | components["schemas"]["Assignment"]["status"]
  | components["schemas"]["CheckResult"]["state"]
  | "held"
  | "remains";

/** Where a person, an application, a request, an access or a part of the installation stands. */
const { status } = defineProps<{ status: Status }>();

const looks = {
  invited: { color: "warning", icon: "i-lucide-mail" },
  active: { color: "success", icon: "i-lucide-circle-check" },
  leaving: { color: "warning", icon: "i-lucide-clock" },
  left: { color: "neutral", icon: "i-lucide-circle-off" },
  retired: { color: "neutral", icon: "i-lucide-circle-off" },
  pending: { color: "warning", icon: "i-lucide-clock" },
  approved: { color: "success", icon: "i-lucide-circle-check" },
  rejected: { color: "error", icon: "i-lucide-circle-x" },
  cancelled: { color: "neutral", icon: "i-lucide-circle-off" },
  held: { color: "success", icon: "i-lucide-circle-check" },
  remains: { color: "error", icon: "i-lucide-triangle-alert" },
  settingUp: { color: "warning", icon: "i-lucide-clock" },
  ok: { color: "success", icon: "i-lucide-circle-check" },
  warning: { color: "warning", icon: "i-lucide-triangle-alert" },
  problem: { color: "error", icon: "i-lucide-circle-x" },
} as const;
const texts = computed<Record<Status, string>>(() => ({
  invited: t("people.status.invited"),
  active: t("people.status.active"),
  leaving: t("people.status.leaving"),
  left: t("people.status.left"),
  retired: t("applications.status.retired"),
  pending: t("access.status.pending"),
  approved: t("access.status.approved"),
  rejected: t("access.status.rejected"),
  cancelled: t("access.status.cancelled"),
  held: t("access.status.held"),
  remains: t("report.state.left"),
  settingUp: t("applications.status.settingUp"),
  ok: t("status.state.ok"),
  warning: t("status.state.warning"),
  problem: t("status.state.problem"),
}));
</script>

<template>
  <UBadge
    :color="looks[status].color"
    :icon="looks[status].icon"
    variant="outline"
    class="shrink-0"
    >{{ texts[status] }}</UBadge
  >
</template>
