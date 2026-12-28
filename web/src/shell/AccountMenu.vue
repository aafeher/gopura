<script setup lang="ts">
import UDropdownMenu from "@nuxt/ui/components/DropdownMenu.vue";
import { computed, ref } from "vue";

import { t } from "../i18n";
import NavigationEntry from "./NavigationEntry.vue";

const { displayName } = defineProps<{ displayName: string }>();
const emit = defineEmits<{ signOut: [] }>();

// Beside the rail, but above the bar at the bottom. The width is "--breakpoint-rail" in main.css.
const beside = matchMedia("(min-width: 45rem)");
const side = ref<"right" | "top">("right");
function place(): void {
  side.value = beside.matches ? "right" : "top";
}

const items = computed(() => [
  [{ type: "label" as const, label: displayName }],
  [
    {
      label: t("account.signOut"),
      icon: "i-lucide-log-out",
      onSelect: () => {
        emit("signOut");
      },
    },
  ],
]);
</script>

<template>
  <!-- Not modal, and inside the navigation: screen readers still find the page, and know where the menu belongs. -->
  <UDropdownMenu
    :items="items"
    :content="{ side, align: 'end' }"
    :modal="false"
    :portal="false"
    @update:open="place"
  >
    <NavigationEntry :label="t('account.title')" icon="i-lucide-circle-user" />
  </UDropdownMenu>
</template>
