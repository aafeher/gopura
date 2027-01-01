<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { ref } from "vue";

import ConfirmDialog from "./ConfirmDialog.vue";

/** A button for something far-reaching: it asks first. */
defineOptions({ inheritAttrs: false });
const props = defineProps<{
  title: string;
  description: string;
  action: string;
  /** What the button in the question says, if it is not the same. */
  answer?: string;
  destructive: boolean;
  /** Fails if it did not work. The problem says why. */
  run: () => Promise<unknown>;
  running: boolean;
  problem: string;
}>();
const emit = defineEmits<{
  asked: [];
  /** The dialog has given the focus back. */
  closed: [];
}>();

const open = ref(false);
/** What the dialog is about. It stays while the dialog closes, although everything has changed by then. */
const question = ref({ title: "", description: "", action: "" });
const dangerous = ref(false);
/** Belongs to the question too: after a lost answer a second click must not do the opposite. */
let answered: () => Promise<unknown> = props.run;
function ask(): void {
  emit("asked");
  const { title, description, action, answer, destructive } = props;
  question.value = { title, description, action: answer ?? action };
  dangerous.value = destructive;
  answered = props.run;
  open.value = true;
}
async function confirm(): Promise<void> {
  if (props.running) return;
  try {
    await answered();
    open.value = false;
  } catch {
    // The dialog says why.
  }
}
</script>

<template>
  <UButton v-bind="$attrs" color="neutral" variant="outline" @click="ask">{{
    action
  }}</UButton>
  <ConfirmDialog
    v-model:open="open"
    v-bind="question"
    :destructive="dangerous"
    :running="running"
    :problem="problem"
    @confirmed="confirm"
    @closed="emit('closed')"
  />
</template>
