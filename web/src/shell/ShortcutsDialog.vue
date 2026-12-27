<script setup lang="ts">
import UModal from "@nuxt/ui/components/Modal.vue";
import { computed } from "vue";

import { t } from "../i18n";
import { usePreferences } from "../preferences";
import ShortcutKeys from "./ShortcutKeys.vue";
import { activeShortcuts, isSingleKey } from "./shortcuts";

const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ closed: [] }>();
const content = {
  onCloseAutoFocus: () => {
    emit("closed");
  },
};
const preferences = usePreferences();
const shown = computed(() =>
  activeShortcuts.filter(
    (shortcut) => preferences.singleKeys || !isSingleKey(shortcut),
  ),
);
</script>

<template>
  <UModal
    v-model:open="open"
    :content="content"
    :title="t('shortcuts.title')"
    :description="
      preferences.singleKeys
        ? t('shortcuts.description')
        : t('shortcuts.singleKeysOff')
    "
  >
    <template #body>
      <dl class="divide-y divide-line">
        <div
          v-for="shortcut in shown"
          :key="shortcut.keys.join(' ')"
          class="flex items-center justify-between gap-4 py-2"
        >
          <dt>{{ shortcut.description() }}</dt>
          <dd class="shrink-0"><ShortcutKeys :keys="shortcut.keys" /></dd>
        </div>
      </dl>
    </template>
  </UModal>
</template>
