<script setup lang="ts">
import { computed } from "vue";
import { useRoute } from "vue-router";

import { t } from "../../i18n";
import { finds } from "../../i18n/find";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { useSearch } from "../../shell/search";
import { useReviews } from "./queries";
import ReviewRow from "./ReviewRow.vue";

/** The open reviews in which the person may decide. What is due first is the first. */
const route = useRoute();
const search = useSearch();
const { data, error, isLoading, refetch } = useReviews();
const found = computed(() =>
  data.value?.reviews.filter(({ application }) =>
    finds(search.value, Object.values(application.name)),
  ),
);
</script>

<template>
  <ListAndDetail
    list="reviews"
    detail="review"
    :title="t('reviews.title')"
    :items="found"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('reviews.search'),
      next: t('reviews.next'),
      previous: t('reviews.previous'),
      empty: data?.reviews.length ? t('reviews.notFound') : t('reviews.empty'),
      choose: data?.reviews.length ? t('reviews.choose') : '',
    }"
    @again="refetch()"
  >
    <template #row="{ item }"><ReviewRow :review="item" /></template>
    <RouterView v-slot="{ Component }">
      <component :is="Component" :key="route.path" />
    </RouterView>
  </ListAndDetail>
</template>
