<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import ItemName from "../../components/ItemName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { language, t, textOf } from "../../i18n";
import { finds } from "../../i18n/find";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { useSearch } from "../../shell/search";
import { type Application, useApplications } from "./queries";

const route = useRoute();
const search = useSearch();
const { data, error, isLoading, refetch } = useApplications();

const found = computed(() => {
  const { compare } = new Intl.Collator(language());
  return data.value?.applications
    .filter((one) =>
      // Somebody may know it by its name in another language.
      finds(search.value, [one.key, ...Object.values(one.name)]),
    )
    .sort((a, b) => compare(textOf(a.name), textOf(b.name)));
});
const known = computed(() =>
  data.value?.applications.find(({ id }) => id === route.params["id"]),
);
/** A form has a primary button of its own. */
const inForm = computed(
  () => route.name !== "applications" && route.name !== "application",
);
const status = ({ ready, status }: Application) =>
  ready ? status : "settingUp";
</script>

<template>
  <ListAndDetail
    list="applications"
    detail="application"
    :title="t('applications.title')"
    :items="found"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('applications.search'),
      next: t('applications.next'),
      previous: t('applications.previous'),
      empty: data?.applications.length
        ? t('applications.notFound')
        : t('applications.empty'),
      choose: t('applications.choose'),
    }"
    @again="refetch()"
  >
    <template v-if="!inForm" #action>
      <UButton
        :to="{ name: 'add-application', query: route.query }"
        icon="i-lucide-plus"
        >{{ t("applications.add.title") }}</UButton
      >
    </template>
    <template #row="{ item }">
      <ItemName :id="item.key" :name="textOf(item.name)" />
      <StatusBadge v-if="status(item) !== 'active'" :status="status(item)" />
    </template>
    <RouterView v-slot="{ Component }">
      <component :is="Component" :key="route.path" :known="known" />
    </RouterView>
  </ListAndDetail>
</template>
