<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import UTooltip from "@nuxt/ui/components/Tooltip.vue";
import { useToast } from "@nuxt/ui/composables/useToast";
import { computed, ref } from "vue";
import { useRoute, useRouter } from "vue-router";

import AccessBar from "../../components/AccessBar.vue";
import ExcludedBy from "../../components/ExcludedBy.vue";
import ItemName from "../../components/ItemName.vue";
import DecisionList from "../../components/DecisionList.vue";
import LoadFailed from "../../components/LoadFailed.vue";
import { t, textOf } from "../../i18n";
import { formatDay, formatNumber, formatTime } from "../../i18n/format";
import { usePreferences } from "../../preferences";
import { proveAndReturn } from "../../session";
import { focusTitle } from "../../shell/focus";
import ShortcutKeys from "../../shell/ShortcutKeys.vue";
import { useShortcuts } from "../../shell/shortcuts";
import DecisionDialog from "./DecisionDialog.vue";
import { type Result, useApprovals } from "./queries";

/** Everything that somebody needs to decide about a request. The page beside the list makes a new one for each. */
const route = useRoute();
const router = useRouter();
const toast = useToast();
const preferences = usePreferences();
const id = String(route.params["id"]);
const { data, error, refetch } = useApprovals();
const approval = computed(() =>
  data.value?.approvals.find((one) => one.id === id),
);
const role = computed(() =>
  approval.value
    ? t("request.roleTitle", {
        application: textOf(approval.value.application.name),
        role: textOf(approval.value.role.name),
      })
    : "",
);
/** The person has another role, so nobody can approve the last step. */
const excluded = computed(
  () =>
    !!approval.value?.excludedBy.length &&
    approval.value.step === approval.value.steps,
);
/** Why the request can only be rejected. */
const refusal = computed(() => {
  if (!approval.value || !data.value) return "";
  if (approval.value.retired) return t("approvals.retired");
  // Days of the calendar are in order as texts too.
  return approval.value.lastDay < data.value.today ? t("approvals.over") : "";
});

/** Why the person decides although somebody else has to. */
function insteadOf(name: string): string {
  switch (approval.value?.as) {
    case "deputy":
      return t("approvals.asDeputy", { name });
    case "owner":
      return t("approvals.asOwner", { name });
    default:
      return t("approvals.inPlaceOf", { name });
  }
}

/** The role is critical, and the last sign-in is too long ago. Nobody has to sign in again for what they cannot approve. */
const unproven = computed(
  () => !!approval.value?.signInAgain && !refusal.value && !excluded.value,
);

const open = ref(false);
/** What the dialog is about. It stays although the request may disappear from the list meanwhile. */
const question = ref<{
  step: number;
  more: boolean;
  result: Result;
  name: string;
  role: string;
}>();
function ask(result: Result): void {
  if (
    !approval.value ||
    (result === "approve" && (refusal.value || excluded.value))
  )
    return;
  if (result === "approve" && unproven.value) {
    proveAndReturn();
    return;
  }
  question.value = {
    step: approval.value.step,
    more: approval.value.step < approval.value.steps,
    result,
    name: approval.value.person.displayName,
    role: role.value,
  };
  open.value = true;
}
useShortcuts([
  {
    keys: ["A"],
    description: () =>
      unproven.value
        ? t("approvals.signInAgain")
        : t("approvals.approve.shortcut"),
    run: () => {
      ask("approve");
    },
  },
  {
    keys: ["R"],
    description: () => t("approvals.reject.shortcut"),
    run: () => {
      ask("reject");
    },
  },
]);

function closed(decided: boolean): void {
  if (!decided || !question.value) {
    // Somebody else was faster, so the button is gone.
    if (!approval.value) focusTitle();
    return;
  }
  // The request leaves the list, unless the next step waits for the same person. So a message says what has become of it.
  const { result, more, name, role } = question.value;
  toast.add({
    title:
      result === "approve"
        ? more
          ? t("approvals.approve.stepDone")
          : t("approvals.approve.done")
        : t("approvals.reject.done"),
    description: t("approvals.about", { name, role }),
    color: "success",
    icon: "i-lucide-circle-check",
  });
  void router.push({ name: "approvals", query: route.query });
}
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
      {{ role || t("approvals.title") }}
    </h2>
    <LoadFailed
      v-if="error && !data"
      class="mt-2"
      :error="error"
      @again="refetch()"
    />
    <div v-else-if="!data" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-5 w-64" />
    </div>
    <p v-else-if="!approval" class="mt-2 text-muted">
      {{ t("approvals.gone") }}
    </p>
    <template v-else>
      <dl class="mt-4 grid gap-x-6 gap-y-1 rail:grid-cols-3 rail:gap-y-4">
        <dt class="text-muted">{{ t("approvals.person") }}</dt>
        <dd class="rail:col-span-2 max-rail:mb-3">
          <ItemName
            :id="approval.person.username"
            :name="approval.person.displayName"
          />
        </dd>
        <dt class="text-muted">{{ t("request.reason") }}</dt>
        <dd
          class="whitespace-pre-line wrap-anywhere rail:col-span-2 max-rail:mb-3"
        >
          {{ approval.reason }}
        </dd>
        <template v-if="approval.heldUntil">
          <dt class="text-muted">{{ t("approvals.held") }}</dt>
          <dd class="rail:col-span-2 max-rail:mb-3">
            {{ formatDay(approval.heldUntil) }}
          </dd>
        </template>
        <dt class="text-muted">{{ t("approvals.duration") }}</dt>
        <dd class="rail:col-span-2 max-rail:mb-3">
          <template v-if="approval.lastDay < data.today">{{
            formatDay(approval.lastDay)
          }}</template>
          <AccessBar
            v-else
            :since="data.today"
            :last-day="approval.lastDay"
            :today="data.today"
          />
        </dd>
        <dt class="text-muted">{{ t("approvals.asked") }}</dt>
        <dd
          class="rail:col-span-2"
          :class="approval.steps > 1 && 'max-rail:mb-3'"
        >
          {{ formatTime(approval.createdAt) }}
        </dd>
        <template v-if="approval.steps > 1">
          <dt class="text-muted">{{ t("approvals.step") }}</dt>
          <dd class="rail:col-span-2">
            {{
              t("approvals.stepOf", {
                step: formatNumber(approval.step),
                steps: formatNumber(approval.steps),
              })
            }}
          </dd>
        </template>
        <template v-if="approval.decisions.length > 0">
          <dt class="text-muted max-rail:mt-3">
            {{ t("approvals.decisions") }}
          </dt>
          <dd class="rail:col-span-2">
            <DecisionList :decisions="approval.decisions" />
          </dd>
        </template>
      </dl>
      <p v-if="refusal" class="mt-6 flex items-start gap-2 text-warning">
        <UIcon name="i-lucide-clock" class="mt-0.5 size-4 shrink-0" />
        {{ refusal }}
      </p>
      <ExcludedBy
        v-if="approval.excludedBy.length"
        class="mt-6"
        :roles="approval.excludedBy"
        :text="
          (role) =>
            excluded
              ? t('approvals.excluded', { role })
              : t('approvals.excludedLater', { role })
        "
      />
      <p v-if="approval.inPlaceOf" class="mt-6 flex items-start gap-2">
        <UIcon name="i-lucide-info" class="mt-0.5 size-4 shrink-0 text-info" />
        {{ insteadOf(approval.inPlaceOf.displayName) }}
      </p>
      <p v-if="unproven" class="mt-6 flex items-start gap-2">
        <UIcon
          name="i-lucide-shield-check"
          class="mt-0.5 size-4 shrink-0 text-info"
        />
        {{ t("approvals.critical") }}
      </p>
      <div class="mt-6 flex flex-wrap gap-2">
        <UTooltip
          v-if="!refusal && !excluded"
          :disabled="!preferences.singleKeys"
        >
          <UButton
            :icon="unproven ? 'i-lucide-log-in' : 'i-lucide-check'"
            @click="ask('approve')"
            >{{
              unproven
                ? t("approvals.signInAgain")
                : t("approvals.approve.action")
            }}</UButton
          >
          <template #content><ShortcutKeys :keys="['A']" /></template>
        </UTooltip>
        <UTooltip :disabled="!preferences.singleKeys">
          <UButton
            color="neutral"
            variant="outline"
            icon="i-lucide-x"
            @click="ask('reject')"
            >{{ t("approvals.reject.action") }}</UButton
          >
          <template #content><ShortcutKeys :keys="['R']" /></template>
        </UTooltip>
      </div>
    </template>
    <!-- With another decision it begins anew: what was written for the one is no reason for the other. -->
    <DecisionDialog
      v-if="question"
      :id="id"
      :key="question.result"
      v-model:open="open"
      v-bind="question"
      @closed="closed"
    />
  </section>
</template>
