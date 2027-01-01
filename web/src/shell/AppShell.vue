<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed, onScopeDispose, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import { connectionLost } from "../connection";
import { useApprovals } from "../features/approvals/queries";
import { useReviews } from "../features/reviews/queries";
import { useTasks } from "../features/tasks/queries";
import { plural, t } from "../i18n";
import { usePreferences } from "../preferences";
import { isAdministrator, signingOut, signOut } from "../session";
import AccountMenu from "./AccountMenu.vue";
import CommandDialog from "./CommandDialog.vue";
import { destinations } from "./destinations";
import NavigationEntry from "./NavigationEntry.vue";
import NotAllowedPage from "./NotAllowedPage.vue";
import { handleShortcuts, useShortcuts } from "./shortcuts";
import ShortcutsDialog from "./ShortcutsDialog.vue";
import { asking, mayLeave } from "./unsaved";
import UnsavedDialog from "./UnsavedDialog.vue";

defineProps<{ displayName: string }>();

const router = useRouter();
const route = useRoute();
const preferences = usePreferences();
const commandsOpen = ref(false);
const shortcutsOpen = ref(false);
const signOutProblem = ref("");
let commandsNext = false;
const commandKeys = ["mod", "K"];
const { data: approvals } = useApprovals();
const { data: reviews } = useReviews();
const { data: tasks } = useTasks();
/** What waits for the person, by page. */
const waiting = computed(() => {
  const requests = approvals.value?.approvals.length ?? 0;
  const access =
    reviews.value?.reviews.reduce((sum, { waiting }) => sum + waiting, 0) ?? 0;
  const entries: Partial<Record<string, { count: number; label: string }>> = {};
  if (requests)
    entries["approvals"] = {
      count: requests,
      label: plural("approvals.waiting", requests),
    };
  if (access)
    entries["reviews"] = {
      count: access,
      label: plural("reviews.waiting", access),
    };
  const todo = tasks.value?.tasks.length ?? 0;
  if (todo)
    entries["tasks"] = { count: todo, label: plural("tasks.waiting", todo) };
  return entries;
});
const mainPages = computed(() =>
  destinations().filter(({ name }) => name !== "settings"),
);

useShortcuts([
  {
    keys: commandKeys,
    description: () => t("commands.title"),
    run: () => {
      if (asking.value) return;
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
  ...destinations().flatMap((page) =>
    page.keys
      ? [
          {
            keys: page.keys,
            description: page.go,
            run: () => void router.push({ name: page.name }),
          },
        ]
      : [],
  ),
]);
onScopeDispose(handleShortcuts(() => preferences.singleKeys));

function shortcutsClosed(): void {
  if (commandsNext) commandsOpen.value = true;
  commandsNext = false;
}

async function leave(): Promise<void> {
  if (!(await mayLeave())) return;
  signOutProblem.value = "";
  const result = await signOut();
  if (!result) return;
  if ("problem" in result) signOutProblem.value = result.problem;
  else
    await router.replace({
      name: "signed-out",
      query: result.everywhere ? {} : { everywhere: "false" },
    });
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
      class="fixed inset-x-0 bottom-0 z-10 flex print:hidden h-14 items-center justify-around border-t border-line bg-rail rail:sticky rail:top-0 rail:h-dvh rail:w-16 rail:shrink-0 rail:flex-col rail:justify-start rail:gap-1 rail:border-t-0 rail:border-e rail:py-3"
    >
      <UIcon
        name="i-lucide-key-round"
        class="mb-4 hidden size-5 text-accent rail:block"
      />
      <NavigationEntry
        v-for="{ name, title, icon, keys, ...page } in mainPages"
        :key="name"
        :class="{ 'max-rail:hidden': 'inMenu' in page }"
        :to="{ name }"
        :label="waiting[name]?.label ?? title()"
        :icon="icon"
        :waiting="waiting[name]?.count ?? 0"
        :keys="keys"
      />
      <NavigationEntry
        class="max-rail:hidden rail:mt-auto"
        :label="t('commands.title')"
        icon="i-lucide-search"
        :keys="commandKeys"
        @click="commandsOpen = true"
      />
      <!-- A phone has room for five entries. There the account has the search, the reviews, the tasks, the settings and the pages for administrators, and the settings have the theme. -->
      <NavigationEntry
        class="max-rail:hidden"
        :label="
          preferences.isDark
            ? t('commands.theme.light')
            : t('commands.theme.dark')
        "
        :icon="preferences.isDark ? 'i-lucide-sun' : 'i-lucide-moon'"
        @click="toggleTheme"
      />
      <NavigationEntry
        class="max-rail:hidden"
        :to="{ name: 'settings' }"
        :label="t('settings.title')"
        icon="i-lucide-settings"
      />
      <AccountMenu
        :display-name="displayName"
        @commands="commandsOpen = true"
        @sign-out="leave"
      />
    </nav>
    <div class="min-w-0 flex-1 pb-14 rail:pb-0 print:pb-0">
      <div role="status" class="print:hidden">
        <p
          v-if="connectionLost"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-warning rail:px-8"
        >
          <UIcon name="i-lucide-wifi-off" class="size-4 shrink-0" />
          {{ t("connection.lost") }}
        </p>
        <p
          v-if="signingOut"
          class="border-b border-line bg-surface px-4 py-2 rail:px-8"
        >
          {{ t("account.signingOut") }}
        </p>
        <p
          v-if="signOutProblem"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-danger rail:px-8"
        >
          <UIcon name="i-lucide-circle-alert" class="size-4 shrink-0" />
          {{ signOutProblem }}
        </p>
        <p
          v-if="preferences.languageFailed && route.name !== 'settings'"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-danger rail:px-8"
        >
          <UIcon name="i-lucide-circle-alert" class="size-4 shrink-0" />
          {{ t("settings.language.failed") }}
        </p>
        <p
          v-if="preferences.saveFailed"
          class="flex items-center gap-2 border-b border-line bg-surface px-4 py-2 text-danger rail:px-8"
        >
          <UIcon name="i-lucide-circle-alert" class="size-4 shrink-0" />
          {{ t("settings.notSaved") }}
        </p>
      </div>
      <main
        id="content"
        tabindex="-1"
        class="mx-auto max-w-7xl p-4 outline-none rail:p-8 print:p-0"
      >
        <NotAllowedPage v-if="route.meta.administrator && !isAdministrator()" />
        <RouterView v-else />
      </main>
    </div>
    <CommandDialog
      v-model:open="commandsOpen"
      @shortcuts="shortcutsOpen = true"
      @sign-out="leave"
    />
    <ShortcutsDialog v-model:open="shortcutsOpen" @closed="shortcutsClosed" />
    <UnsavedDialog />
  </div>
</template>
