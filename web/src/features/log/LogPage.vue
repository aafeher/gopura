<script setup lang="ts">
import UFormField from "@nuxt/ui/components/FormField.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USelect from "@nuxt/ui/components/Select.vue";
import { computed } from "vue";
import { useRoute, useRouter } from "vue-router";

import { t, textOf } from "../../i18n";
import { formatTime } from "../../i18n/format";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { type Entry, type Filter, type Kind, useLog } from "./queries";
import { actionText, kindTexts } from "./texts";

const route = useRoute();
const router = useRouter();

const everything = "all";
const text = (name: string) => {
  const value = route.query[name];
  return typeof value === "string" ? value : "";
};
const isKind = (value: string): value is Kind =>
  Object.hasOwn(kindTexts(), value);
/** Whether the calendar has this day. */
const isDay = (value: string) => {
  const day = new Date(`${value}T00:00:00Z`);
  return (
    !Number.isNaN(day.getTime()) && day.toISOString().slice(0, 10) === value
  );
};
/** The filter stands in the address, so that it can be linked. What makes no sense there counts as missing. */
const filter = computed<Filter>(() => {
  const [search, kind] = [text("search"), text("kind")];
  const day = (name: string) => (isDay(text(name)) ? text(name) : "");
  const [since, until] = [day("since"), day("until")];
  return {
    ...(search && { search }),
    ...(isKind(kind) && { kind }),
    ...(since && { since }),
    ...(until && { until }),
  };
});
function choose(name: "kind" | "since" | "until", value: string): void {
  const query = { ...route.query, [name]: value };
  // eslint-disable-next-line @typescript-eslint/no-dynamic-delete -- One of three fixed names.
  if (!value) delete query[name];
  void router.replace({
    ...(route.name && { name: route.name, params: route.params }),
    query,
  });
}
const kinds = computed(() => [
  { label: t("log.filter.all"), value: everything },
  ...Object.entries(kindTexts()).map(([value, label]) => ({ label, value })),
]);

const { data, error, isLoading, hasNextPage, loadNextPage, refetch } = useLog(
  () => filter.value,
);
const entries = computed(() =>
  data.value?.pages.flatMap((page) => page.entries),
);

/** Whom and what the entry is about. */
function about({ person, application, role }: Entry): string {
  const where = application && textOf(application.name);
  const what =
    where && role
      ? t("request.roleTitle", { application: where, role: textOf(role.name) })
      : where;
  if (!person) return what ?? "";
  return what
    ? t("approvals.about", { name: person.displayName, role: what })
    : person.displayName;
}
</script>

<template>
  <ListAndDetail
    list="log"
    detail="log-entry"
    :title="t('log.title')"
    :items="entries"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('log.search'),
      next: t('log.next'),
      previous: t('log.previous'),
      empty: t('log.empty'),
      choose: t('log.choose'),
    }"
    :more="hasNextPage ? () => loadNextPage() : undefined"
    @again="refetch()"
  >
    <template #filters>
      <div class="grid gap-3 rail:grid-cols-2">
        <UFormField :label="t('log.filter.kind')" class="rail:col-span-2">
          <USelect
            :model-value="filter.kind ?? everything"
            :items="kinds"
            class="w-full"
            @update:model-value="
              choose('kind', $event === everything ? '' : $event)
            "
          />
        </UFormField>
        <UFormField :label="t('log.filter.since')">
          <UInput
            :model-value="filter.since ?? ''"
            type="date"
            :max="filter.until"
            class="w-full"
            :ui="{ base: 'font-mono' }"
            @change="choose('since', ($event.target as HTMLInputElement).value)"
          />
        </UFormField>
        <UFormField :label="t('log.filter.until')">
          <UInput
            :model-value="filter.until ?? ''"
            type="date"
            :min="filter.since"
            class="w-full"
            :ui="{ base: 'font-mono' }"
            @change="choose('until', ($event.target as HTMLInputElement).value)"
          />
        </UFormField>
        <p class="text-12 text-muted rail:col-span-2">
          {{ t("log.filter.days") }}
        </p>
      </div>
    </template>
    <template #row="{ item: entry }">
      <span class="block min-w-0">
        <span class="block font-medium">{{ actionText(entry.action) }}</span>
        <span class="block text-muted wrap-anywhere">{{ about(entry) }}</span>
        <time :datetime="entry.at" class="block text-12 text-muted">{{
          formatTime(entry.at)
        }}</time>
      </span>
    </template>
    <RouterView v-slot="{ Component }">
      <component :is="Component" :key="route.path" />
    </RouterView>
  </ListAndDetail>
</template>
