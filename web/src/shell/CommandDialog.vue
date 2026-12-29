<script setup lang="ts">
import UCommandPalette from "@nuxt/ui/components/CommandPalette.vue";
import UModal from "@nuxt/ui/components/Modal.vue";
import { computed, watch } from "vue";
import { useRouter } from "vue-router";

import { languageNames, t } from "../i18n";
import { usePreferences } from "../preferences";
import { destinations } from "./destinations";
import ShortcutKeys from "./ShortcutKeys.vue";

const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ shortcuts: []; signOut: [] }>();

const router = useRouter();
const preferences = usePreferences();

interface Command {
  label: string;
  icon: string;
  keys?: readonly string[];
  onSelect: () => void;
}

// Runs when the dialog has given the focus back. Before that, it would take it from the new page.
let chosen: (() => void) | undefined;
const command = (
  label: string,
  icon: string,
  run: () => void,
  keys?: readonly string[],
): Command => ({
  label,
  icon,
  keys: preferences.singleKeys ? keys : undefined,
  onSelect: () => {
    chosen = run;
    open.value = false;
  },
});
// Opened again before the last command ran: it must not run later.
watch(open, (isOpen) => {
  if (isOpen) chosen = undefined;
});
const content = {
  onCloseAutoFocus: () => {
    chosen?.();
    chosen = undefined;
  },
};

const groups = computed(() => [
  {
    id: "pages",
    label: t("commands.pages"),
    items: destinations().map(({ name, title, icon, keys }) =>
      command(title(), icon, () => void router.push({ name }), keys),
    ),
  },
  {
    id: "actions",
    label: t("commands.actions"),
    items: [
      command(t("commands.theme.dark"), "i-lucide-moon", () => {
        preferences.setTheme("dark");
      }),
      command(t("commands.theme.light"), "i-lucide-sun", () => {
        preferences.setTheme("light");
      }),
      command(t("commands.theme.system"), "i-lucide-monitor", () => {
        preferences.setTheme("system");
      }),
      ...languageNames.map(([tag, name]) =>
        command(t("commands.language", { name }), "i-lucide-languages", () => {
          void preferences.chooseLanguage(tag);
        }),
      ),
      command(
        t("shortcuts.show"),
        "i-lucide-keyboard",
        () => {
          emit("shortcuts");
        },
        ["?"],
      ),
      command(t("account.signOut"), "i-lucide-log-out", () => {
        emit("signOut");
      }),
    ],
  },
]);
</script>

<template>
  <UModal
    v-model:open="open"
    :title="t('commands.title')"
    :description="t('commands.description')"
    :content="content"
  >
    <template #content>
      <UCommandPalette
        :groups="groups"
        :placeholder="t('commands.placeholder')"
        :fuse="{ fuseOptions: { ignoreDiacritics: true } }"
        class="h-96 max-h-full"
        close
        @update:open="open = $event"
      >
        <template #item-trailing="{ item }">
          <ShortcutKeys v-if="item.keys" :keys="item.keys" />
        </template>
      </UCommandPalette>
    </template>
  </UModal>
</template>
