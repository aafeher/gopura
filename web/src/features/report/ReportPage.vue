<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USelect from "@nuxt/ui/components/Select.vue";
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";

import ItemName from "../../components/ItemName.vue";
import LoadFailed from "../../components/LoadFailed.vue";
import LoadingRows from "../../components/LoadingRows.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { language, plural, t, textOf } from "../../i18n";
import { formatDay, isDay } from "../../i18n/format";
import PageTitle from "../../shell/PageTitle.vue";
import { csvOf, save, separatorOf } from "./csv";
import HeldRow from "./HeldRow.vue";
import { useReport } from "./queries";
import { portalRoleTexts, tableOf } from "./rows";

/** Who had access on a day, for whoever has to prove it. */
const route = useRoute();
const router = useRouter();
const everything = "all";
const text = (name: string) => {
  const value = route.query[name];
  return typeof value === "string" ? value : "";
};
/** Both stand in the address, so that a report can be linked. What makes no sense there counts as missing. */
const day = computed(() => (isDay(text("day")) ? text("day") : ""));
function choose(name: "application" | "day", value: string): void {
  const query = { ...route.query, [name]: value };
  // eslint-disable-next-line @typescript-eslint/no-dynamic-delete -- One of two fixed names.
  if (!value) delete query[name];
  void router.replace({ name: "report", query });
}

const { data, error, refetch } = useReport(() => day.value);
const chosen = computed(
  () =>
    data.value?.applications.find(({ id }) => id === text("application"))?.id,
);
const choices = computed(() => [
  { label: t("report.allApplications"), value: everything },
  ...(data.value?.applications ?? []).map(({ id, name }) => ({
    label: textOf(name),
    value: id,
  })),
]);
const applications = computed(() =>
  data.value?.applications
    .filter(({ id }) => !chosen.value || id === chosen.value)
    .map((application) => ({
      ...application,
      access:
        data.value?.access.filter(
          (one) => one.applicationId === application.id,
        ) ?? [],
    })),
);
const controls = computed(() => [
  { key: "5.15", text: t("report.controls.rules") },
  { key: "5.16", text: t("report.controls.identities") },
  { key: "5.18", text: t("report.controls.rights") },
  { key: "8.2", text: t("report.controls.privileged") },
]);

function saveTable(): void {
  if (data.value)
    save(
      `access-${data.value.day}.csv`,
      csvOf(tableOf(data.value, chosen.value), separatorOf(language())),
    );
}
function print(): void {
  window.print();
}
</script>

<template>
  <div class="max-w-240">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <PageTitle :text="t('report.title')" />
      <div class="flex flex-wrap gap-2 print:hidden">
        <UButton
          color="neutral"
          variant="outline"
          icon="i-lucide-download"
          :disabled="!data"
          @click="saveTable"
          >{{ t("report.csv") }}</UButton
        >
        <UButton
          color="neutral"
          variant="outline"
          icon="i-lucide-printer"
          :disabled="!data"
          @click="print"
          >{{ t("report.print") }}</UButton
        >
      </div>
    </div>
    <p class="mt-2 text-muted">{{ t("report.description") }}</p>
    <div class="mt-4 grid gap-3 rail:grid-cols-2 print:hidden">
      <UFormField :label="t('report.day')">
        <UInput
          :model-value="day || (data?.day ?? '')"
          type="date"
          :max="data?.today"
          class="w-full"
          :ui="{ base: 'font-mono' }"
          @change="choose('day', ($event.target as HTMLInputElement).value)"
        />
      </UFormField>
      <UFormField :label="t('report.column.application')">
        <USelect
          :model-value="chosen ?? everything"
          :items="choices"
          class="w-full"
          @update:model-value="
            choose('application', $event === everything ? '' : $event)
          "
        />
      </UFormField>
    </div>

    <LoadFailed v-if="error" class="mt-6" :error="error" @again="refetch()" />
    <LoadingRows v-else-if="!data" class="mt-6" />
    <template v-else>
      <div class="mt-6" role="status">
        <h2 class="text-18 font-semibold">
          {{
            t(data.day === data.today ? "report.untilNow" : "report.onDay", {
              day: formatDay(data.day),
            })
          }}
        </h2>
      </div>
      <!-- The choice is not on paper. -->
      <p v-if="chosen" class="mt-1 hidden print:block">
        {{ t("report.only") }}
      </p>
      <p class="mt-1 text-muted">
        {{ plural("report.differences", data.differences) }}
        {{
          data.checkedOn
            ? t("report.compared", { day: formatDay(data.checkedOn) })
            : t("report.neverCompared")
        }}
      </p>
      <p v-if="applications?.length === 0" class="mt-4 text-muted">
        {{ t("report.noApplications") }}
      </p>
      <section
        v-for="application in applications"
        :key="application.id"
        class="mt-6"
      >
        <div class="flex flex-wrap items-center gap-2 print:break-after-avoid">
          <h3 class="text-16 font-semibold wrap-anywhere">
            {{ textOf(application.name) }}
          </h3>
          <StatusBadge v-if="application.retired" status="retired" />
        </div>
        <p
          v-if="application.connection === 'manual'"
          class="text-12 text-muted"
        >
          {{ t("report.manual") }}
        </p>
        <p v-if="application.access.length === 0" class="mt-2 text-muted">
          {{ t("report.nobody") }}
        </p>
        <ul
          v-else
          class="mt-2 divide-y divide-line rounded-card border border-line bg-surface"
        >
          <li v-for="held in application.access" :key="held.id" class="p-4">
            <HeldRow :held="held" :day="data.day" />
          </li>
        </ul>
      </section>
      <section v-if="!chosen" class="mt-6">
        <h3 class="text-16 font-semibold print:break-after-avoid">
          {{ t("report.portalRoles") }}
        </h3>
        <ul
          class="mt-2 divide-y divide-line rounded-card border border-line bg-surface"
        >
          <li
            v-for="(one, index) in data.portalRoles"
            :key="index"
            class="flex flex-wrap justify-between gap-x-6 gap-y-1 p-4 print:break-inside-avoid"
          >
            <ItemName
              :id="one.person.username"
              :name="one.person.displayName"
            />
            <p>
              {{ portalRoleTexts()[one.role] }}
              <span class="block text-12 text-muted">{{
                t("report.since", { day: formatDay(one.since) })
              }}</span>
              <span v-if="one.endedOn" class="block text-12 text-muted">{{
                t("report.ended", { day: formatDay(one.endedOn) })
              }}</span>
            </p>
          </li>
        </ul>
      </section>
      <section class="mt-8 print:break-inside-avoid">
        <h3 class="text-16 font-semibold">{{ t("report.controls.title") }}</h3>
        <p class="mt-1 text-muted">{{ t("report.controls.description") }}</p>
        <dl class="mt-3 space-y-3">
          <div v-for="control in controls" :key="control.key">
            <dt class="font-medium">
              {{ t("report.controls.iso", { control: control.key }) }}
            </dt>
            <dd class="text-muted">{{ control.text }}</dd>
          </div>
          <div>
            <dt class="font-medium">{{ t("report.controls.nis") }}</dt>
            <dd class="text-muted">{{ t("report.controls.policies") }}</dd>
          </div>
        </dl>
      </section>
    </template>
  </div>
</template>
