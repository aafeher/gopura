<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import ConfirmedButton from "../../components/ConfirmedButton.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, plural, t, textOf } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import ConnectionValues from "./ConnectionValues.vue";
import ExclusionList from "./ExclusionList.vue";
import {
  type Application,
  type Details,
  useApplication,
  useSetActive,
} from "./queries";
import ReviewSection from "./ReviewSection.vue";

/** The page beside the list makes a new one of these for each application. */
const { known } = defineProps<{
  /** What the list knows already. */
  known: Application | undefined;
}>();

const route = useRoute();
const id = String(route.params["id"]);
const { data: details, error, refetch } = useApplication(id);
/** Until the answer is there, it is what the list knows. */
const application = computed(() => details.value ?? known);
const name = computed(() =>
  application.value ? textOf(application.value.name) : "",
);

const {
  mutateAsync: setActive,
  isLoading: changing,
  error: problem,
  reset,
} = useSetActive(id);
const access = computed(() => {
  const active = application.value?.status !== "retired";
  const byHand = application.value?.connection === "manual";
  return {
    destructive: active,
    run: () => setActive(!active),
    running: changing.value,
    problem: problem.value ? failureText(problem.value) : "",
    ...(active
      ? {
          title: t("applications.access.endTitle", { name: name.value }),
          description: t(
            byHand
              ? "applications.access.endDescriptionManual"
              : "applications.access.endDescription",
          ),
          action: t("applications.access.end"),
        }
      : {
          title: t("applications.access.giveTitle", { name: name.value }),
          description: t(
            byHand
              ? "applications.access.giveDescriptionManual"
              : "applications.access.giveDescription",
          ),
          action: t("applications.access.give"),
        }),
  };
});

/** Who decides about a request for a role: one sentence, or one for each step. */
function deciders({ approvers }: Details["roles"][number]): string[] {
  return approvers.map(({ kind, person }, at) => {
    if (approvers.length > 1)
      return t("applications.roles.stepDecides", {
        number: formatNumber(at + 1),
        name:
          person?.displayName ??
          (kind === "application_owner"
            ? t("applications.roles.byOwner")
            : t("applications.roles.byManager")),
      });
    if (person)
      return t("applications.roles.personDecides", {
        name: person.displayName,
      });
    return kind === "application_owner"
      ? t("applications.roles.ownerDecides")
      : t("applications.roles.managerDecides");
  });
}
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
        <template v-if="application">{{ name }}</template>
        <template v-else-if="error">{{ t("applications.title") }}</template>
        <template v-else>
          <span class="sr-only">{{ t("list.loadingDetails") }}</span>
          <USkeleton aria-hidden="true" class="h-6 w-48" />
        </template>
      </h2>
      <UButton
        v-if="details"
        :to="{ name: 'edit-application', params: { id }, query: route.query }"
        color="neutral"
        variant="outline"
        icon="i-lucide-pencil"
        >{{ t("applications.edit.action") }}</UButton
      >
    </div>
    <div v-if="error" class="mt-2" role="alert">
      <p class="mb-4 text-danger">{{ failureText(error) }}</p>
      <UButton color="neutral" variant="outline" @click="refetch()">{{
        t("list.again")
      }}</UButton>
    </div>
    <div v-else-if="!application" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-5 w-64" />
    </div>
    <template v-if="application">
      <p
        v-if="details && textOf(details.description)"
        class="mt-2 whitespace-pre-line wrap-anywhere"
      >
        {{ textOf(details.description) }}
      </p>
      <dl class="mt-4 grid gap-x-6 gap-y-1 rail:grid-cols-3 rail:gap-y-3">
        <dt class="text-muted">{{ t("applications.status.title") }}</dt>
        <dd class="rail:col-span-2 flex flex-wrap gap-2 max-rail:mb-3">
          <StatusBadge :status="application.status" />
          <StatusBadge v-if="!application.ready" status="settingUp" />
        </dd>
        <dt class="text-muted">{{ t("applications.address") }}</dt>
        <dd class="rail:col-span-2 max-rail:mb-3">
          <a
            :href="application.url"
            target="_blank"
            rel="noreferrer"
            class="text-accent wrap-anywhere underline-offset-4 hover:underline"
            >{{ application.url
            }}<UIcon
              name="i-lucide-external-link"
              class="ms-1.5 inline-block size-4 align-text-bottom"
            /><span class="sr-only">{{ t("applications.newTab") }}</span></a
          >
        </dd>
        <template v-if="details">
          <dt class="text-muted">{{ t("applications.owner") }}</dt>
          <dd class="rail:col-span-2">
            <RouterLink
              v-if="details.owner"
              :to="{ name: 'person', params: { id: details.owner.id } }"
              class="text-accent underline-offset-4 hover:underline"
              >{{ details.owner.displayName }}</RouterLink
            >
            <template v-else>{{ t("applications.nobody") }}</template>
          </dd>
        </template>
      </dl>
      <div role="status">
        <p
          v-if="!application.ready"
          class="mt-4 flex items-start gap-2 text-warning"
        >
          <UIcon name="i-lucide-clock" class="mt-0.5 size-4 shrink-0" />
          {{ t("applications.settingUp") }}
        </p>
      </div>
      <template v-if="details">
        <div class="mt-6 border-t border-line pt-6">
          <h3 class="text-16 font-semibold">
            {{ t("applications.roles.title") }}
          </h3>
          <ul class="mt-2 divide-y divide-line">
            <li
              v-for="role in details.roles"
              :key="role.id"
              class="flex items-start justify-between gap-2 py-3"
            >
              <div class="min-w-0 pt-2.5">
                <div class="flex flex-wrap items-baseline gap-x-3">
                  <span class="font-medium wrap-anywhere">{{
                    textOf(role.name)
                  }}</span>
                  <span class="font-mono text-12 text-muted wrap-anywhere">{{
                    role.key
                  }}</span>
                </div>
                <p
                  v-if="textOf(role.description)"
                  class="mt-1 whitespace-pre-line text-muted wrap-anywhere"
                >
                  {{ textOf(role.description) }}
                </p>
                <ul class="mt-1 text-12 text-subtle">
                  <li v-for="(line, at) in deciders(role)" :key="at">
                    {{ line }}
                  </li>
                  <li v-if="role.maxDays">
                    {{ plural("applications.roles.atMost", role.maxDays) }}
                  </li>
                  <li v-if="role.critical">
                    {{ t("applications.roles.isCritical") }}
                  </li>
                  <li v-if="!role.requestable">
                    {{ t("applications.roles.closed") }}
                  </li>
                </ul>
              </div>
              <UButton
                :to="{
                  name: 'edit-role',
                  params: { id, role: role.id },
                  query: route.query,
                }"
                color="neutral"
                variant="ghost"
                icon="i-lucide-pencil"
                :aria-label="
                  t('applications.roles.editTitle', { name: textOf(role.name) })
                "
              />
            </li>
          </ul>
          <UButton
            :to="{ name: 'add-role', params: { id }, query: route.query }"
            color="neutral"
            variant="outline"
            icon="i-lucide-plus"
            class="mt-2"
            >{{ t("applications.roles.add") }}</UButton
          >
        </div>
        <div class="mt-6 border-t border-line pt-6">
          <ExclusionList :application="details" />
        </div>
        <div class="mt-6 border-t border-line pt-6">
          <ReviewSection :application="details" />
        </div>
        <div class="mt-6 border-t border-line pt-6">
          <ConnectionValues
            v-if="details.connection !== 'manual'"
            :application="details"
          />
          <template v-else>
            <h3 class="text-16 font-semibold">
              {{ t("applications.connection.title") }}
            </h3>
            <p class="mt-2">{{ t("applications.connection.manualNow") }}</p>
          </template>
        </div>
        <div class="mt-6 border-t border-line pt-6">
          <h3 class="text-16 font-semibold">
            {{ t("applications.access.title") }}
          </h3>
          <p class="mt-2 text-muted">
            {{
              details.status === "retired"
                ? t(
                    details.connection === "manual"
                      ? "applications.access.hasNotManual"
                      : "applications.access.hasNot",
                  )
                : t("applications.access.has")
            }}
          </p>
          <ConfirmedButton v-bind="access" class="mt-4" @asked="reset" />
        </div>
      </template>
    </template>
  </section>
</template>
