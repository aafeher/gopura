<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import { computed } from "vue";
import { useRoute } from "vue-router";

import ItemName from "../../components/ItemName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { t } from "../../i18n";
import ListAndDetail from "../../shell/ListAndDetail.vue";
import { useSearch } from "../../shell/search";
import { usePeople } from "./queries";

const route = useRoute();
const search = useSearch();
const { data, error, isLoading, hasNextPage, loadNextPage, refetch } =
  usePeople(() => search.value);
const people = computed(() => data.value?.pages.flatMap((page) => page.people));
const canInvite = computed(() => data.value?.pages.at(-1)?.canInvite);
const known = computed(() =>
  people.value?.find(({ id }) => id === route.params["id"]),
);
</script>

<template>
  <ListAndDetail
    list="people"
    detail="person"
    :title="t('people.title')"
    :items="people"
    :loading="isLoading"
    :error="error"
    :texts="{
      search: t('people.search'),
      next: t('people.next'),
      previous: t('people.previous'),
      empty: t('people.empty'),
      choose: t('people.choose'),
    }"
    :more="hasNextPage ? () => loadNextPage() : undefined"
    @again="refetch()"
  >
    <template v-if="canInvite && route.name !== 'invite-person'" #action>
      <UButton
        :to="{ name: 'invite-person', query: route.query }"
        icon="i-lucide-user-plus"
        >{{ t("people.invite.title") }}</UButton
      >
    </template>
    <template v-if="canInvite === false" #note>
      <p class="flex items-start gap-2 text-muted">
        <UIcon name="i-lucide-mail-x" class="mt-0.5 size-4 shrink-0" />
        {{ t("people.noMail") }}
      </p>
    </template>
    <template #row="{ item: person }">
      <ItemName :id="person.username" :name="person.displayName" />
      <StatusBadge v-if="person.status !== 'active'" :status="person.status" />
      <span
        v-else-if="person.administrator"
        class="shrink-0 text-12 text-muted"
        >{{ t("people.administrator") }}</span
      >
      <span v-else-if="person.auditor" class="shrink-0 text-12 text-muted">{{
        t("people.auditor")
      }}</span>
    </template>
    <RouterView v-slot="{ Component }">
      <component
        :is="Component"
        :key="route.path"
        :known="known"
        :can-invite="canInvite"
      />
    </RouterView>
  </ListAndDetail>
</template>
