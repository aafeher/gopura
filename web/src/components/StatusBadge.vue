<script setup lang="ts">
import UBadge from "@nuxt/ui/components/Badge.vue";
import { computed } from "vue";

import type { components } from "../api/generated/schema";
import { t } from "../i18n";

type Status = components["schemas"]["Person"]["status"];

/** Whether somebody can sign in, or not yet, or no longer. */
const { status } = defineProps<{ status: Status }>();

const looks = {
  invited: { color: "warning", icon: "i-lucide-mail" },
  active: { color: "success", icon: "i-lucide-circle-check" },
  leaving: { color: "warning", icon: "i-lucide-clock" },
  left: { color: "neutral", icon: "i-lucide-circle-off" },
} as const;
const texts = computed<Record<Status, string>>(() => ({
  invited: t("people.status.invited"),
  active: t("people.status.active"),
  leaving: t("people.status.leaving"),
  left: t("people.status.left"),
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
