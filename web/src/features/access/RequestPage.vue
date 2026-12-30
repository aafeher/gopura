<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import RoleName from "../../components/RoleName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { t, textOf } from "../../i18n";
import { finds } from "../../i18n/find";
import { textOrder } from "../../i18n/format";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { useSearch } from "../../shell/search";
import { type Requestable, useCatalog } from "./queries";

/** What somebody can ask for. The form opens beside it. */
const route = useRoute();
const search = useSearch();
const { data, error, isLoading, refetch } = useCatalog();

const found = computed(() => {
  const order = textOrder();
  return data.value?.applications
    .toSorted((a, b) => order(textOf(a.name), textOf(b.name)))
    .flatMap(({ roles, ...application }) =>
      roles.map((role): Requestable => ({ ...role, application })),
    )
    .filter(({ name, application }) =>
      // Somebody may know it by its name in another language.
      finds(search.value, [
        application.key,
        ...Object.values(application.name),
        ...Object.values(name),
      ]),
    );
});
</script>

<template>
  <ListAndDetail
    list="request"
    detail="request-role"
    :title="t('request.title')"
    :items="found"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('request.search'),
      next: t('request.next'),
      previous: t('request.previous'),
      empty: data?.applications.length
        ? t('request.notFound')
        : t('request.empty'),
      choose: t('request.choose'),
    }"
    @again="refetch()"
  >
    <template #row="{ item }">
      <RoleName :application="item.application" :role="item" />
      <StatusBadge v-if="item.heldUntil" status="held" />
      <StatusBadge v-else-if="item.pendingId" status="pending" />
    </template>
    <RouterView v-slot="{ Component }">
      <component :is="Component" :key="route.path" />
    </RouterView>
  </ListAndDetail>
</template>
