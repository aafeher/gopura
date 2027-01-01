<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed } from "vue";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import ItemName from "../../components/ItemName.vue";
import { failureText, t, textOf } from "../../i18n";
import { formatDate, formatDay } from "../../i18n/format";
import { session } from "../../session";
import { type Item, useDecide } from "./queries";

/** One access in a review. To keep it is one click. To remove it asks first, because it ends at once. */
const { id, item, closed } = defineProps<{
  /** The ID of the review. */
  id: string;
  item: Item;
  closed: boolean;
}>();
const emit = defineEmits<{ decided: []; failed: [reason: string] }>();

const role = computed(() => textOf(item.role.name));
const about = computed(() => ({
  name: item.person.displayName,
  role: role.value,
}));
const keep = useDecide(id, item.assignmentId);
const remove = useDecide(id, item.assignmentId);
const running = computed(() => keep.isLoading.value || remove.isLoading.value);

async function keepIt(): Promise<void> {
  if (running.value) return;
  try {
    await keep.mutateAsync("keep");
    emit("decided");
  } catch (error) {
    // The row says why, as long as it is there.
    emit("failed", failureText(error));
  }
}
async function removeIt(): Promise<void> {
  try {
    await remove.mutateAsync("remove");
  } catch (error) {
    emit("failed", failureText(error));
    throw error;
  }
  // The button is gone together with its question.
  emit("decided");
}
const own = computed(
  () =>
    session.value.state === "open" && session.value.personId === item.person.id,
);
/** What became of it, and through whom. */
const result = computed(() => {
  if (!item.result) return "";
  if (!item.by) return t("reviews.item.removedByItself");
  const values = {
    name: item.by.displayName,
    day: item.decidedAt ? formatDate(item.decidedAt) : "",
  };
  return item.result === "keep"
    ? t("reviews.item.kept", values)
    : t("reviews.item.removed", values);
});
</script>

<template>
  <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
    <div class="min-w-0">
      <ItemName :id="item.person.username" :name="item.person.displayName" />
      <p class="mt-1 wrap-anywhere">{{ role }}</p>
      <p class="text-12 text-muted">
        {{
          t("reviews.item.time", {
            since: formatDate(item.since),
            until: formatDay(item.lastDay),
          })
        }}
      </p>
    </div>
    <p v-if="item.result" class="flex items-start gap-2 text-muted">
      <UIcon
        :name="
          item.result === 'keep' ? 'i-lucide-circle-check' : 'i-lucide-circle-x'
        "
        class="mt-0.5 size-4 shrink-0"
        :class="item.result === 'keep' ? 'text-success' : 'text-danger'"
      />
      <span class="wrap-anywhere">{{ result }}</span>
    </p>
    <p v-else-if="!closed && !item.mayDecide" class="text-muted">
      {{ t(own ? "reviews.item.own" : "reviews.item.ofOwner") }}
    </p>
    <p v-else-if="closed" class="text-muted">
      {{ t("reviews.item.stays") }}
    </p>
    <div v-else class="flex flex-wrap gap-2">
      <UButton
        data-open
        icon="i-lucide-check"
        color="neutral"
        variant="outline"
        :loading="keep.isLoading.value"
        :aria-label="t('reviews.keep.one', about)"
        @click="keepIt"
        >{{ t("reviews.keep.action") }}</UButton
      >
      <ConfirmedButton
        :title="t('reviews.remove.title', about)"
        :description="t('reviews.remove.description')"
        :action="t('reviews.remove.action')"
        :aria-label="t('reviews.remove.one', about)"
        destructive
        :run="removeIt"
        :running="running"
        :problem="remove.error.value ? failureText(remove.error.value) : ''"
        icon="i-lucide-x"
        @asked="remove.reset"
      />
    </div>
    <p
      v-if="keep.error.value && !item.result"
      role="alert"
      class="w-full text-danger"
    >
      {{ failureText(keep.error.value) }}
    </p>
  </div>
</template>
