<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, t } from "../../i18n";
import { formatTime } from "../../i18n/format";
import { type Person, useInviteAgain, usePerson } from "./queries";

/** The page beside the list makes a new one of these for each person. */
const { known } = defineProps<{
  /** What the list knows already. */
  known: Person | undefined;
  canInvite: boolean | undefined;
}>();

const id = String(useRoute().params["id"]);
const { data: person, error, refetch } = usePerson(id, () => known);
const {
  mutate: inviteAgain,
  isLoading: sending,
  data: renewed,
  error: problem,
} = useInviteAgain(id);

const invitation = computed(() => {
  const sent = person.value?.invitation;
  if (!sent) return { failed: true, text: t("people.invitation.failed") };
  if (new Date(sent.expiresAt) <= new Date())
    return { failed: true, text: t("people.invitation.expired") };
  return {
    failed: false,
    text: t("people.invitation.sent", {
      date: formatTime(sent.sentAt),
      end: formatTime(sent.expiresAt),
    }),
  };
});
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      tabindex="-1"
      data-title
      class="text-18 font-semibold wrap-anywhere outline-none"
    >
      <template v-if="person">{{ person.displayName }}</template>
      <template v-else-if="error">{{ t("people.title") }}</template>
      <template v-else>
        <span class="sr-only">{{ t("people.loadingPerson") }}</span>
        <USkeleton aria-hidden="true" class="h-6 w-48" />
      </template>
    </h2>
    <div v-if="error" class="mt-2" role="alert">
      <p class="mb-4 text-danger">{{ failureText(error) }}</p>
      <UButton color="neutral" variant="outline" @click="refetch()">{{
        t("people.again")
      }}</UButton>
    </div>
    <div v-else-if="!person" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-5 w-64" />
    </div>
    <template v-if="person">
      <dl class="mt-4 grid gap-x-6 gap-y-1 rail:grid-cols-3 rail:gap-y-3">
        <dt class="text-muted">{{ t("people.status.title") }}</dt>
        <dd
          class="rail:col-span-2 flex flex-wrap items-center gap-3 max-rail:mb-3"
        >
          <StatusBadge :status="person.status" />
          <span v-if="person.administrator">{{
            t("people.administrator")
          }}</span>
        </dd>
        <dt class="text-muted">{{ t("people.username") }}</dt>
        <dd class="rail:col-span-2 font-mono wrap-anywhere max-rail:mb-3">
          {{ person.username }}
        </dd>
        <template v-if="person.email">
          <dt class="text-muted">{{ t("people.email") }}</dt>
          <dd class="rail:col-span-2 wrap-anywhere">{{ person.email }}</dd>
        </template>
      </dl>
      <div
        v-if="person.status === 'invited'"
        class="mt-6 border-t border-line pt-6"
      >
        <h3 class="text-16 font-semibold">
          {{ t("people.invitation.title") }}
        </h3>
        <p
          class="mt-2 flex items-start gap-2"
          :class="{ 'text-warning': invitation.failed }"
        >
          <UIcon
            :name="
              invitation.failed ? 'i-lucide-triangle-alert' : 'i-lucide-mail'
            "
            class="mt-0.5 size-4 shrink-0"
          />
          {{ invitation.text }}
        </p>
        <template v-if="canInvite">
          <UButton
            color="neutral"
            variant="outline"
            class="mt-4"
            :loading="sending"
            @click="inviteAgain()"
            >{{ t("people.invitation.action") }}</UButton
          >
          <p class="mt-2 text-muted">{{ t("people.invitation.note") }}</p>
        </template>
        <div role="status">
          <p v-if="renewed?.invitation" class="mt-4 text-success">
            {{ t("people.invitation.sentAgain") }}
          </p>
        </div>
        <div role="alert">
          <p v-if="problem" class="mt-4 text-danger">
            {{ failureText(problem) }}
          </p>
          <p
            v-else-if="renewed && !renewed.invitation && !sending"
            class="mt-4 text-danger"
          >
            {{ t("people.invitation.failedAgain") }}
          </p>
        </div>
      </div>
    </template>
  </section>
</template>
