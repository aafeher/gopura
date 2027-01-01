<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UModal from "@nuxt/ui/components/Modal.vue";
import UTextarea from "@nuxt/ui/components/Textarea.vue";
import { computed, ref, watch } from "vue";

import { RequestFailed } from "../../api/client";
import { failureText, t } from "../../i18n";
import { proveAndReturn, session } from "../../session";
import { useSubmission } from "../../shell/submission";
import { keepDraft, takeDraft } from "../../storage";
import { type Result, useDecide } from "./queries";

/**
 * The last step of a decision: what it means, and a few words for whoever has asked. It cannot be closed while the decision
 * is under way, because nobody could take it back.
 */
const { id, step, more, result, name, role } = defineProps<{
  id: string;
  /** The one that was shown. Somebody may decide about it meanwhile. */
  step: number;
  /** Somebody decides after this, and reads the comment too. */
  more: boolean;
  result: Result;
  /** Whose access it is, and to what. */
  name: string;
  role: string;
}>();
const open = defineModel<boolean>("open", { required: true });
/** The dialog has given the focus back. */
const emit = defineEmits<{ closed: [decided: boolean] }>();

const { mutateAsync: decide, isLoading: running, error, reset } = useDecide(id);
const form = ref<HTMLFormElement>();
/** What was typed here waits while the person has to sign in again. Nobody else gets to see it. */
const draft = () =>
  [
    session.value.state === "open" ? session.value.personId : "",
    id,
    result,
  ].join(" ");
const comment = ref(takeDraft(draft()));
let kept = false;
const missing = ref(false);
let decided = false;
const submission = useSubmission(
  form,
  () => open.value && !kept && comment.value.trim() !== "",
);

watch(open, (now) => {
  if (!now) return;
  missing.value = false;
  reset();
});
const wrong = computed(
  () =>
    missing.value ||
    (error.value instanceof RequestFailed &&
      error.value.problem.errors?.some(
        ({ location }) => location === "body.comment",
      )),
);

/** The role is critical, and the page was open for longer than a sign-in is fresh. */
const unproven = computed(
  () =>
    error.value instanceof RequestFailed &&
    error.value.problem.code === "session.not_fresh",
);

async function submit(): Promise<void> {
  if (running.value || decided) return;
  if (unproven.value) {
    kept = keepDraft(draft(), comment.value);
    proveAndReturn();
    return;
  }
  const text = comment.value.trim();
  missing.value = result === "reject" && !text;
  if (missing.value) {
    form.value?.querySelector("textarea")?.focus();
    return;
  }
  await submission(
    () => decide({ step, result, ...(text && { comment: text }) }),
    () => {
      decided = true;
      open.value = false;
    },
    () => t("approvals.failed", { name }),
  );
}
/** The keyboard, the page behind the dialog and its button ask for this. */
function show(wanted: boolean): void {
  if (wanted || !running.value) open.value = wanted;
}
const content = {
  // Before that, the dialog would take the focus from the new page.
  onCloseAutoFocus: () => {
    emit("closed", decided);
  },
};
</script>

<template>
  <UModal
    :open="open"
    :content="content"
    :close="{ disabled: running }"
    :title="
      result === 'approve'
        ? more
          ? t('approvals.approve.stepTitle', { name })
          : t('approvals.approve.title', { name })
        : t('approvals.reject.title', { name })
    "
    :description="role"
    :ui="{ footer: 'justify-end gap-2 flex-wrap' }"
    @update:open="show"
  >
    <template #body>
      <form
        id="decision"
        ref="form"
        novalidate
        autocomplete="off"
        @submit.prevent="submit"
        @keydown.ctrl.enter.prevent="submit"
        @keydown.meta.enter.prevent="submit"
      >
        <UFormField
          name="comment"
          :label="
            result === 'approve'
              ? t('approvals.approve.comment')
              : t('approvals.reject.comment')
          "
          :help="
            more && result === 'approve'
              ? t('approvals.commentHelpNext')
              : t('approvals.commentHelp')
          "
          :error="wrong && t('approvals.reject.commentMissing')"
        >
          <UTextarea
            v-model="comment"
            autofocus
            :rows="3"
            autoresize
            :maxrows="12"
            maxlength="1000"
            class="w-full"
          />
        </UFormField>
        <p v-if="error && !wrong" class="mt-4 text-danger" role="alert">
          {{ failureText(error) }}
        </p>
      </form>
    </template>
    <template #footer>
      <UButton
        color="neutral"
        variant="outline"
        :disabled="running"
        @click="open = false"
        >{{ t("confirm.cancel") }}</UButton
      >
      <UButton
        type="submit"
        form="decision"
        :color="result === 'approve' ? 'primary' : 'error'"
        :loading="running"
        >{{
          unproven
            ? t("approvals.signInAgain")
            : result === "approve"
              ? t("approvals.approve.action")
              : t("approvals.reject.action")
        }}</UButton
      >
    </template>
  </UModal>
</template>
