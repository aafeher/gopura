<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed, ref } from "vue";
import { useRoute } from "vue-router";

import ConfirmDialog from "../../components/ConfirmDialog.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, t } from "../../i18n";
import { formatTime } from "../../i18n/format";
import { lookAgain, session } from "../../session";
import {
  type Person,
  useInviteAgain,
  usePerson,
  useSetAdministrator,
} from "./queries";

/** The page beside the list makes a new one of these for each person. */
const { known } = defineProps<{
  /** What the list knows already. */
  known: Person | undefined;
  canInvite: boolean | undefined;
}>();

const route = useRoute();
const id = String(route.params["id"]);
const { data: details, error, refetch } = usePerson(id);
/** Until the answer is there, it is what the list knows. */
const person = computed(() => details.value ?? known);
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

const isMyself = computed(
  () => session.value.state === "open" && session.value.personId === id,
);
const asking = ref(false);
const {
  mutateAsync: setAdministrator,
  isLoading: changing,
  error: refusal,
  reset,
} = useSetAdministrator(id);
/** What the dialog is about. It stays while the dialog closes, although the person has changed. */
const ending = ref(false);
function ask(): void {
  reset();
  ending.value = person.value?.administrator === true;
  asking.value = true;
}
async function confirm(): Promise<void> {
  if (changing.value) return;
  try {
    await setAdministrator(!ending.value);
    asking.value = false;
  } catch {
    // The dialog says why. Perhaps the person here is no longer an administrator.
    void lookAgain();
  }
}
const role = computed(() => {
  const name = person.value?.displayName ?? "";
  return ending.value
    ? {
        title: t("people.role.endTitle", { name }),
        description: t("people.role.endDescription"),
        action: t("people.role.end"),
      }
    : {
        title: t("people.role.giveTitle", { name }),
        description: t("people.role.giveDescription"),
        action: t("people.role.give"),
      };
});
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <div class="flex flex-wrap items-start justify-between gap-2">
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
      <UButton
        v-if="details"
        :to="{ name: 'edit-person', params: { id }, query: route.query }"
        color="neutral"
        variant="outline"
        icon="i-lucide-pencil"
        >{{ t("people.edit.action") }}</UButton
      >
    </div>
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
          <dd class="rail:col-span-2 wrap-anywhere max-rail:mb-3">
            {{ person.email }}
          </dd>
        </template>
        <template v-if="details">
          <dt class="text-muted">{{ t("people.manager.title") }}</dt>
          <dd class="rail:col-span-2">
            <RouterLink
              v-if="details.manager"
              :to="{ name: 'person', params: { id: details.manager.id } }"
              class="text-accent underline-offset-4 hover:underline"
              >{{ details.manager.displayName }}</RouterLink
            >
            <template v-else>{{ t("people.manager.nobody") }}</template>
          </dd>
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
      <div
        v-if="details?.status === 'active'"
        class="mt-6 border-t border-line pt-6"
      >
        <h3 class="text-16 font-semibold">{{ t("people.role.title") }}</h3>
        <p class="mt-2 text-muted">
          {{
            isMyself
              ? t("people.role.own")
              : details.administrator
                ? t("people.role.has")
                : t("people.role.hasNot")
          }}
        </p>
        <UButton
          v-if="!isMyself"
          color="neutral"
          variant="outline"
          class="mt-4"
          @click="ask"
          >{{
            details.administrator ? t("people.role.end") : t("people.role.give")
          }}</UButton
        >
        <ConfirmDialog
          v-model:open="asking"
          v-bind="role"
          :destructive="ending"
          :running="changing"
          :problem="refusal ? failureText(refusal) : ''"
          @confirmed="confirm"
        />
      </div>
    </template>
  </section>
</template>
