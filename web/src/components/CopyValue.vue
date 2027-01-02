<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { onScopeDispose, ref } from "vue";

import { t } from "../i18n";

/** A value that somebody carries over to another program. */
const { value } = defineProps<{
  value: string;
  label: string;
  /** What is shown instead of a value that nobody reads. */
  shown?: string;
}>();

const result = ref<"copied" | "failed">();
let waiting: ReturnType<typeof setTimeout> | undefined;
async function copy(): Promise<void> {
  clearTimeout(waiting);
  try {
    await navigator.clipboard.writeText(value);
    result.value = "copied";
  } catch {
    result.value = "failed";
  }
  waiting = setTimeout(() => (result.value = undefined), 4000);
}
onScopeDispose(() => {
  clearTimeout(waiting);
});
</script>

<template>
  <div class="flex items-start gap-2">
    <div class="min-w-0 flex-1 py-2.5">
      <span v-if="shown" class="block">{{ shown }}</span>
      <span v-else class="block font-mono text-13 wrap-anywhere select-all">{{
        value
      }}</span>
      <span role="status" class="block text-12">
        <span v-if="result === 'copied'" class="text-success">{{
          t("copy.done")
        }}</span>
        <span v-else-if="result === 'failed'" class="text-danger">{{
          t("copy.failed")
        }}</span>
      </span>
    </div>
    <UButton
      color="neutral"
      variant="ghost"
      square
      :icon="result === 'copied' ? 'i-lucide-check' : 'i-lucide-copy'"
      :aria-label="t('copy.action', { name: label })"
      @click="copy"
    />
  </div>
</template>
