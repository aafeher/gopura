<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import UIcon from "@nuxt/ui/components/Icon.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed, nextTick, onScopeDispose, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import PersonName from "../../components/PersonName.vue";
import StatusBadge from "../../components/StatusBadge.vue";
import { failureText, t } from "../../i18n";
import PageTitle from "../../shell/PageTitle.vue";
import { useShortcuts } from "../../shell/shortcuts";
import { usePeople } from "./queries";

const route = useRoute();
const router = useRouter();

const search = computed(() =>
  typeof route.query["search"] === "string" ? route.query["search"] : "",
);
const typed = ref(search.value);
let waiting: ReturnType<typeof setTimeout> | undefined;
watch(typed, (value) => {
  clearTimeout(waiting);
  const wanted = value.trim();
  if (wanted === search.value) return;
  waiting = setTimeout(() => {
    void router.replace({
      ...(route.name && { name: route.name, params: route.params }),
      query: wanted ? { search: wanted } : {},
    });
  }, 250);
});
onScopeDispose(() => {
  clearTimeout(waiting);
});
// The back button changes the address too.
watch(search, (value) => {
  if (value !== typed.value.trim()) typed.value = value;
});

const { data, error, isLoading, hasNextPage, loadNextPage, refetch } =
  usePeople(() => search.value);
const people = computed(() => data.value?.pages.flatMap((page) => page.people));
const canInvite = computed(() => data.value?.pages.at(-1)?.canInvite);
const known = computed(() =>
  people.value?.find(({ id }) => id === route.params["id"]),
);

/** Below 1024 px either the list or what is beside it. */
const besideOpen = computed(() => route.name !== "people");

const list = ref<HTMLElement>();
const searchField = ref<{ inputRef: HTMLInputElement | null }>();

const links = () => [...(list.value?.querySelectorAll<HTMLElement>("a") ?? [])];
/** Moves the focus in the list. It begins at the chosen person. */
function move(step: 1 | -1): void {
  const all = links();
  const at = all.findIndex((link) => link === document.activeElement);
  const chosen = all.findIndex((link) => link.ariaCurrent === "true");
  const next = at >= 0 ? at + step : Math.max(chosen, 0);
  all[Math.min(Math.max(next, 0), all.length - 1)]?.focus();
}

useShortcuts([
  {
    keys: ["/"],
    description: () => t("people.search"),
    run: () => searchField.value?.inputRef?.focus(),
  },
  {
    keys: ["J"],
    description: () => t("people.next"),
    run: () => {
      move(1);
    },
  },
  {
    keys: ["K"],
    description: () => t("people.previous"),
    run: () => {
      move(-1);
    },
  },
  {
    keys: ["Escape"],
    description: () => t("people.back"),
    run: () => {
      if (route.name === "edit-person")
        void router.push({
          name: "person",
          params: route.params,
          query: route.query,
        });
      else if (besideOpen.value)
        void router.push({ name: "people", query: route.query });
    },
  },
]);

// Back in the list, the focus returns to where it came from.
watch(
  () => route.params["id"],
  (now, before) => {
    if (now || route.name !== "people") return;
    void nextTick(() => {
      links()
        .find((link) => link.dataset["person"] === before)
        ?.focus();
    });
  },
  { flush: "post" },
);

const loadingMore = ref(false);
async function more(): Promise<void> {
  const before = links().length;
  loadingMore.value = true;
  await loadNextPage();
  loadingMore.value = false;
  await nextTick();
  // The button moves down or disappears, so the focus goes to the first new row.
  links()[before]?.focus();
}
</script>

<template>
  <div class="lg:-my-8 lg:flex lg:gap-8">
    <div
      class="flex flex-col gap-4 lg:sticky lg:top-0 lg:h-dvh lg:w-96 lg:shrink-0 lg:py-8"
    >
      <div
        class="flex min-h-10 flex-wrap items-center justify-between gap-2"
        :class="{ 'max-lg:sr-only': besideOpen }"
      >
        <PageTitle :text="t('people.title')" />
        <UButton
          v-if="canInvite && route.name !== 'invite-person'"
          :to="{ name: 'invite-person', query: route.query }"
          :class="{ 'max-lg:hidden': besideOpen }"
          icon="i-lucide-user-plus"
          >{{ t("people.invite.title") }}</UButton
        >
      </div>
      <p
        v-if="canInvite === false"
        class="flex items-start gap-2 text-muted"
        :class="{ 'max-lg:hidden': besideOpen }"
      >
        <UIcon name="i-lucide-mail-x" class="mt-0.5 size-4 shrink-0" />
        {{ t("people.noMail") }}
      </p>
      <UInput
        ref="searchField"
        v-model="typed"
        type="search"
        icon="i-lucide-search"
        maxlength="255"
        :placeholder="t('people.search')"
        :aria-label="t('people.search')"
        :class="{ 'max-lg:hidden': besideOpen }"
        @keydown.down.prevent="move(1)"
      />
      <div
        class="min-h-0 overflow-y-auto rounded-card border border-line bg-surface"
        :class="{ 'max-lg:hidden': besideOpen }"
        :aria-busy="isLoading"
      >
        <div v-if="error && !people" class="p-4" role="alert">
          <p class="mb-4 text-danger">{{ failureText(error) }}</p>
          <UButton color="neutral" variant="outline" @click="refetch()">{{
            t("people.again")
          }}</UButton>
        </div>
        <div v-else-if="!people">
          <span class="sr-only" role="status">{{ t("people.loading") }}</span>
          <div
            v-for="row in 6"
            :key="row"
            aria-hidden="true"
            class="space-y-2 border-b border-line px-4 py-3 last:border-b-0"
          >
            <USkeleton class="h-4 w-40" />
            <USkeleton class="h-3 w-24" />
          </div>
        </div>
        <p v-else-if="people.length === 0" class="p-4 text-muted" role="status">
          {{ t("people.empty") }}
        </p>
        <template v-else>
          <ul
            ref="list"
            class="divide-y divide-line"
            @keydown.down.prevent="move(1)"
            @keydown.up.prevent="move(-1)"
          >
            <li v-for="person in people" :key="person.id">
              <RouterLink
                v-slot="{ href, navigate }"
                :to="{
                  name: 'person',
                  params: { id: person.id },
                  query: route.query,
                }"
                custom
              >
                <a
                  :href="href"
                  :data-person="person.id"
                  :aria-current="
                    person.id === route.params['id'] ? 'true' : undefined
                  "
                  class="flex min-h-11 items-center justify-between gap-3 border-s-2 border-transparent px-4 py-2.5 -outline-offset-2 hover:bg-raised-hover aria-[current=true]:border-accent aria-[current=true]:bg-raised"
                  @click="navigate"
                >
                  <PersonName
                    :name="person.displayName"
                    :username="person.username"
                  />
                  <StatusBadge
                    v-if="person.status !== 'active'"
                    :status="person.status"
                  />
                  <span
                    v-else-if="person.administrator"
                    class="shrink-0 text-12 text-muted"
                    >{{ t("people.administrator") }}</span
                  >
                </a>
              </RouterLink>
            </li>
          </ul>
          <div
            v-if="error || hasNextPage"
            class="space-y-2 border-t border-line p-2"
          >
            <p v-if="error" class="p-2 text-danger" role="alert">
              {{ failureText(error) }}
            </p>
            <UButton
              v-if="hasNextPage"
              color="neutral"
              variant="ghost"
              block
              :loading="loadingMore"
              @click="more"
              >{{ t("people.more") }}</UButton
            >
          </div>
        </template>
      </div>
    </div>
    <div class="min-w-0 flex-1 lg:py-8">
      <template v-if="besideOpen">
        <UButton
          :to="{ name: 'people', query: route.query }"
          color="neutral"
          variant="ghost"
          icon="i-lucide-arrow-left"
          class="mb-4 lg:hidden"
          >{{ t("people.back") }}</UButton
        >
        <RouterView v-slot="{ Component }">
          <component
            :is="Component"
            :key="route.path"
            :known="known"
            :can-invite="canInvite"
          />
        </RouterView>
      </template>
      <p v-else class="mt-14 text-muted max-lg:hidden">
        {{ t("people.choose") }}
      </p>
    </div>
  </div>
</template>
