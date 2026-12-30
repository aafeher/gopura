<script setup lang="ts">
import UDropdownMenu from "@nuxt/ui/components/DropdownMenu.vue";
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { t } from "../i18n";
import { destinations } from "./destinations";
import { focusTitle } from "./focus";
import NavigationEntry from "./NavigationEntry.vue";

const { displayName } = defineProps<{ displayName: string }>();
const emit = defineEmits<{ commands: []; signOut: [] }>();
const route = useRoute();
const router = useRouter();

// Beside the rail, but above the bar at the bottom. The width is "--breakpoint-rail" in main.css.
const beside = matchMedia("(min-width: 45rem)");
const side = ref<"right" | "top">("right");
function place(): void {
  side.value = beside.matches ? "right" : "top";
}

// Runs when the menu has closed. The new page gets the focus, and not the button of the menu. If something is
// asked first, the focus can return to the button afterwards.
let chosen: (() => void) | undefined;
function changed(open: boolean): void {
  if (open) chosen = undefined;
  place();
}
function closed(event: Event): void {
  if (!chosen) return;
  event.preventDefault();
  document.querySelector<HTMLElement>("nav [aria-haspopup=menu]")?.focus();
  chosen();
  chosen = undefined;
}

const items = computed(() => [
  [{ type: "label" as const, label: displayName }],
  [
    // The rail has entries for them.
    ...(side.value === "top"
      ? [
          {
            label: t("commands.title"),
            icon: "i-lucide-search",
            onSelect: () => {
              chosen = () => {
                emit("commands");
              };
            },
          },
          ...destinations()
            .filter(
              (page) => page.name === "settings" || "administrator" in page,
            )
            .map(({ name, title, icon }) => ({
              label: title(),
              icon,
              onSelect: () => {
                chosen = () => {
                  // The page is open already.
                  if (route.name === name) focusTitle();
                  else void router.push({ name });
                };
              },
            })),
        ]
      : []),
    {
      label: t("account.signOut"),
      icon: "i-lucide-log-out",
      onSelect: () => {
        chosen = () => {
          emit("signOut");
        };
      },
    },
  ],
]);
</script>

<template>
  <!-- Not modal, and inside the navigation: screen readers still find the page, and know where the menu belongs. -->
  <UDropdownMenu
    :items="items"
    :content="{ side, align: 'end', onCloseAutoFocus: closed }"
    :modal="false"
    :portal="false"
    @update:open="changed"
  >
    <NavigationEntry :label="t('account.title')" icon="i-lucide-circle-user" />
  </UDropdownMenu>
</template>
