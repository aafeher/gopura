<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import { onScopeDispose, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { connectionLost } from "../connection";
import { t } from "../i18n";
import { usePreferences } from "../preferences";
import CommandDialog from "./CommandDialog.vue";
import { destinations } from "./destinations";
import NavigationEntry from "./NavigationEntry.vue";
import { handleShortcuts, useShortcuts } from "./shortcuts";
import ShortcutsDialog from "./ShortcutsDialog.vue";

const router = useRouter();
const route = useRoute();
const preferences = usePreferences();
const commandsOpen = ref(false);
const shortcutsOpen = ref(false);
let commandsNext = false;
const [home, settings] = destinations;
const commandKeys = ["mod", "K"];

useShortcuts([
  {
    keys: commandKeys,
    description: () => t("commands.title"),
    run: () => {
      if (shortcutsOpen.value) {
        // The list gives the focus back first. Otherwise the palette could not return it later.
        commandsNext = true;
        shortcutsOpen.value = false;
      } else commandsOpen.value = !commandsOpen.value;
    },
  },
  {
    keys: ["?"],
    description: () => t("shortcuts.show"),
    run: () => {
      shortcutsOpen.value = true;
    },
  },
  {
    keys: home.keys,
    description: () => t("shortcuts.goHome"),
    run: () => void router.push({ name: "home" }),
  },
]);
onScopeDispose(handleShortcuts(() => preferences.singleKeys));

function shortcutsClosed(): void {
  if (commandsNext) commandsOpen.value = true;
  commandsNext = false;
}

function toggleTheme(): void {
  preferences.setTheme(preferences.isDark ? "light" : "dark");
}
</script>

<template>
  <!-- "isolate" keeps the navigation behind the dialogs. -->
  <div class="isolate min-h-dvh rail:flex">
    <a
      href="#content"
      class="sr-only z-20 rounded-control bg-surface p-3 text-accent focus:not-sr-only focus:fixed focus:start-2 focus:top-2"
    >
      {{ t("navigation.skip") }}
    </a>
    <nav
      :aria-label="t('navigation.title')"
      class="fixed inset-x-0 bottom-0 z-10 flex h-14 items-center justify-around border-t border-line bg-rail rail:sticky rail:top-0 rail:h-dvh rail:w-16 rail:shrink-0 rail:flex-col rail:justify-start rail:gap-1 rail:border-t-0 rail:border-e rail:py-3"
    >
      <UIcon
        name="i-lucide-key-round"
        class="mb-4 hidden size-5 text-accent rail:block"
      />
      <NavigationEntry
        :to="{ name: home.name }"
        :label="home.title()"
        :icon="home.icon"
        :keys="home.keys"
      />
      <NavigationEntry
        class="rail:mt-auto"
        :label="t('commands.title')"
        icon="i-lucide-search"
        :keys="commandKeys"
        @click="commandsOpen = true"
      />
      <NavigationEntry
        :label="
          preferences.isDark
            ? t('commands.theme.light')
            : t('commands.theme.dark')
        "
        :icon="preferences.isDark ? 'i-lucide-sun' : 'i-lucide-moon'"
        @click="toggleTheme"
      />
      <NavigationEntry
        :to="{ name: settings.name }"
        :label="settings.title()"
        :icon="settings.icon"
      />
    </nav>
    <div class="min-w-0 flex-1 pb-14 rail:pb-0">
      <div role="status">
        <p
          v-if="connectionLost"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-warning rail:px-8"
        >
          <UIcon name="i-lucide-wifi-off" class="size-4 shrink-0" />
          {{ t("connection.lost") }}
        </p>
        <p
          v-if="preferences.languageFailed && route.name !== settings.name"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-danger rail:px-8"
        >
          <UIcon name="i-lucide-circle-alert" class="size-4 shrink-0" />
          {{ t("settings.language.failed") }}
        </p>
      </div>
      <main
        id="content"
        tabindex="-1"
        class="mx-auto max-w-7xl p-4 outline-none rail:p-8"
      >
        <RouterView />
      </main>
    </div>
    <CommandDialog
      v-model:open="commandsOpen"
      @shortcuts="shortcutsOpen = true"
    />
    <ShortcutsDialog v-model:open="shortcutsOpen" @closed="shortcutsClosed" />
  </div>
</template>
