<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { useRoute } from "vue-router";

import { plural, t, textOf } from "../../i18n";
import { formatList } from "../../i18n/format";
import EndExclusion from "./EndExclusion.vue";
import type { Details } from "./queries";

/** The roles that nobody may have together with one of this application, and who has both all the same. */
const { application } = defineProps<{ application: Details }>();
type Exclusion = Details["exclusions"][number];

const route = useRoute();
/** The role of this application, then the other one, with its application if that is another one. */
const pair = ({ role, other }: Exclusion): [string, string] => [
  textOf(role.name),
  other.application.id === application.id
    ? textOf(other.name)
    : t("request.roleTitle", {
        application: textOf(other.application.name),
        role: textOf(other.name),
      }),
];
function holders({ holders, holderCount }: Exclusion): string {
  const more = holderCount - holders.length;
  return formatList([
    ...holders.map((one) => one.displayName),
    ...(more > 0 ? [plural("applications.exclusions.more", more)] : []),
  ]);
}
</script>

<template>
  <h3 class="text-16 font-semibold">
    {{ t("applications.exclusions.title") }}
  </h3>
  <p class="mt-2 text-muted">{{ t("applications.exclusions.description") }}</p>
  <ul v-if="application.exclusions.length" class="mt-2 divide-y divide-line">
    <li
      v-for="one in application.exclusions"
      :key="one.id"
      class="flex items-start justify-between gap-2 py-3"
    >
      <div class="min-w-0 pt-2.5">
        <p class="font-medium wrap-anywhere">
          {{
            t("applications.exclusions.pair", {
              one: pair(one)[0],
              other: pair(one)[1],
            })
          }}
        </p>
        <p class="mt-1 whitespace-pre-line text-muted wrap-anywhere">
          {{ one.reason }}
        </p>
        <p
          v-if="one.holderCount > 0"
          class="mt-1 flex items-start gap-2 text-warning"
        >
          <UIcon
            name="i-lucide-triangle-alert"
            class="mt-0.5 size-4 shrink-0"
          />
          <span class="wrap-anywhere">{{
            t("applications.exclusions.both", { people: holders(one) })
          }}</span>
        </p>
      </div>
      <EndExclusion
        :id="one.id"
        :application="application.id"
        :one="pair(one)[0]"
        :other="pair(one)[1]"
      />
    </li>
  </ul>
  <UButton
    :to="{
      name: 'add-exclusion',
      params: { id: application.id },
      query: route.query,
    }"
    color="neutral"
    variant="outline"
    icon="i-lucide-plus"
    class="mt-4"
    >{{ t("applications.exclusions.add") }}</UButton
  >
</template>
