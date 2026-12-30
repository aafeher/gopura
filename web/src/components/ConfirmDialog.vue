<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UModal from "@nuxt/ui/components/Modal.vue";

import { t } from "../i18n";

/**
 * Asks before something destructive or far-reaching. The title names the object, the description the consequence, and
 * the button what it does. It stays open until the action has worked.
 */
defineProps<{
  title: string;
  description: string;
  action: string;
  /** What the other button does, if "Cancel" does not say it. */
  cancel?: string;
  destructive?: boolean;
  running: boolean;
  /** Why it did not work. */
  problem: string;
}>();
const open = defineModel<boolean>("open", { required: true });
const emit = defineEmits<{ confirmed: []; closed: [] }>();
const content = {
  onCloseAutoFocus: () => {
    emit("closed");
  },
};
</script>

<template>
  <UModal
    v-model:open="open"
    :content="content"
    :title="title"
    :description="description"
    :ui="{ footer: 'justify-end gap-2 flex-wrap' }"
  >
    <template v-if="problem" #body>
      <p class="text-danger" role="alert">{{ problem }}</p>
    </template>
    <template #footer>
      <UButton color="neutral" variant="outline" @click="open = false">{{
        cancel ?? t("confirm.cancel")
      }}</UButton>
      <UButton
        :color="destructive ? 'error' : 'primary'"
        :loading="running"
        @click="emit('confirmed')"
        >{{ action }}</UButton
      >
    </template>
  </UModal>
</template>
