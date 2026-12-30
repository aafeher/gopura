<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import { t } from "../../i18n";
import { finds } from "../../i18n/find";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { useSearch } from "../../shell/search";
import ApprovalRow from "./ApprovalRow.vue";
import { useApprovals } from "./queries";

/** The requests that wait for the person. The oldest has waited longest, so it is the first. */
const route = useRoute();
const search = useSearch();
const { data, error, isLoading, refetch } = useApprovals();
const found = computed(() =>
  data.value?.approvals.filter(({ person, application, role }) =>
    finds(search.value, [
      person.displayName,
      person.username,
      ...Object.values(application.name),
      ...Object.values(role.name),
    ]),
  ),
);
</script>

<template>
  <ListAndDetail
    list="approvals"
    detail="approval"
    :title="t('approvals.title')"
    :items="found"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('approvals.search'),
      next: t('approvals.next'),
      previous: t('approvals.previous'),
      empty: data?.approvals.length
        ? t('approvals.notFound')
        : t('approvals.empty'),
      choose: data?.approvals.length ? t('approvals.choose') : '',
    }"
    @again="refetch()"
  >
    <template #row="{ item }"><ApprovalRow :approval="item" /></template>
    <RouterView v-slot="{ Component }">
      <component :is="Component" :key="route.path" />
    </RouterView>
  </ListAndDetail>
</template>
