<script setup lang="ts" generic="Item extends { id: string }">
import UButton from "@nuxt/ui/components/Button.vue";
import UInput from "@nuxt/ui/components/Input.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { computed, nextTick, onScopeDispose, ref, watch } from "vue";
import { useRoute, useRouter } from "vue-router";

import { failureText, t } from "../i18n";
import PageTitle from "./PageTitle.vue";
import { useSearch } from "./search";
import { useShortcuts } from "./shortcuts";
import { pendingQuestion } from "./unsaved";

/**
 * A list, and beside it the page of the chosen entry, which is the default slot. Below 1024 px it is either the one or the
 * other. The search stands in the address, and the page looks for it.
 */
const { list, detail, items, texts, more } = defineProps<{
  /** The name of the page without a chosen entry. */
  list: string;
  /** The name of the page of an entry. Its address has the ID. */
  detail: string;
  title: string;
  /** Missing until they are known. */
  items: Item[] | undefined;
  loading: boolean;
  error: unknown;
  texts: {
    search: string;
    next: string;
    previous: string;
    empty: string;
    choose: string;
  };
  /** Adds the next entries, if there are any. */
  more?: (() => Promise<unknown>) | undefined;
}>();
const emit = defineEmits<{ again: [] }>();
defineSlots<{
  /** The button above the list. */
  action?: () => unknown;
  note?: () => unknown;
  /** Below the search. */
  filters?: () => unknown;
  row: (props: { item: Item }) => unknown;
  default: () => unknown;
}>();

const route = useRoute();
const router = useRouter();

const search = useSearch();
const typed = ref(search.value);
let waiting: ReturnType<typeof setTimeout> | undefined;
function searchSoon(): void {
  clearTimeout(waiting);
  const wanted = typed.value.trim();
  if (wanted === search.value) return;
  waiting = setTimeout(() => {
    // A new address now would replace the one that the person is asked about.
    const question = pendingQuestion();
    if (question) {
      void question.then(searchSoon);
      return;
    }
    const others = { ...route.query };
    delete others["search"];
    void router.replace({
      ...(route.name && { name: route.name, params: route.params }),
      query: wanted ? { ...others, search: wanted } : others,
    });
  }, 250);
}
watch(typed, searchSoon);
onScopeDispose(() => {
  clearTimeout(waiting);
});
// The back button changes the address too.
watch(search, (value) => {
  if (value !== typed.value.trim()) typed.value = value;
});

/** Below 1024 px either the list or what is beside it. */
const besideOpen = computed(() => route.name !== list);

const entries = ref<HTMLElement>();
const searchField = ref<{ inputRef: HTMLInputElement | null }>();

const links = () => [
  ...(entries.value?.querySelectorAll<HTMLElement>("a") ?? []),
];
/** Moves the focus in the list. It begins at the chosen entry. */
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
    description: () => texts.search,
    run: () => searchField.value?.inputRef?.focus(),
  },
  {
    keys: ["J"],
    description: () => texts.next,
    run: () => {
      move(1);
    },
  },
  {
    keys: ["K"],
    description: () => texts.previous,
    run: () => {
      move(-1);
    },
  },
  {
    keys: ["Escape"],
    description: () => t("list.back"),
    run: () => {
      if (!besideOpen.value) return;
      // From a form back to its entry, and from there to the list.
      const toEntry = route.params["id"] && route.name !== detail;
      void router.push({
        name: toEntry ? detail : list,
        params: toEntry ? { id: route.params["id"] } : {},
        query: route.query,
      });
    },
  },
]);

// Back in the list, the focus returns to where it came from.
watch(
  () => route.params["id"],
  (now, before) => {
    if (now || route.name !== list) return;
    void nextTick(() => {
      links()
        .find((link) => link.dataset["entry"] === before)
        ?.focus();
    });
  },
  { flush: "post" },
);

const loadingMore = ref(false);
async function showMore(): Promise<void> {
  const before = links().length;
  loadingMore.value = true;
  await more?.();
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
        <PageTitle :text="title" />
        <div v-if="$slots.action" :class="{ 'max-lg:hidden': besideOpen }">
          <slot name="action" />
        </div>
      </div>
      <div v-if="$slots.note" :class="{ 'max-lg:hidden': besideOpen }">
        <slot name="note" />
      </div>
      <UInput
        ref="searchField"
        v-model="typed"
        type="search"
        icon="i-lucide-search"
        maxlength="255"
        :placeholder="texts.search"
        :aria-label="texts.search"
        :class="{ 'max-lg:hidden': besideOpen }"
        @keydown.down.prevent="move(1)"
      />
      <div v-if="$slots.filters" :class="{ 'max-lg:hidden': besideOpen }">
        <slot name="filters" />
      </div>
      <div
        class="min-h-0 overflow-y-auto rounded-card border border-line bg-surface"
        :class="{ 'max-lg:hidden': besideOpen }"
        :aria-busy="loading"
      >
        <div v-if="error && !items" class="p-4" role="alert">
          <p class="mb-4 text-danger">{{ failureText(error) }}</p>
          <UButton color="neutral" variant="outline" @click="emit('again')">{{
            t("list.again")
          }}</UButton>
        </div>
        <div v-else-if="!items">
          <span class="sr-only" role="status">{{ t("list.loading") }}</span>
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
        <p v-else-if="items.length === 0" class="p-4 text-muted" role="status">
          {{ texts.empty }}
        </p>
        <template v-else>
          <ul
            ref="entries"
            class="divide-y divide-line"
            @keydown.down.prevent="move(1)"
            @keydown.up.prevent="move(-1)"
          >
            <li v-for="item in items" :key="item.id">
              <RouterLink
                v-slot="{ href, navigate }"
                :to="{
                  name: detail,
                  params: { id: item.id },
                  query: route.query,
                }"
                custom
              >
                <a
                  :href="href"
                  :data-entry="item.id"
                  :aria-current="
                    item.id === route.params['id'] ? 'true' : undefined
                  "
                  class="flex min-h-11 items-center justify-between gap-3 border-s-2 border-transparent px-4 py-2.5 -outline-offset-2 hover:bg-raised-hover aria-[current=true]:border-accent aria-[current=true]:bg-raised"
                  @click="navigate"
                >
                  <slot name="row" :item="item" />
                </a>
              </RouterLink>
            </li>
          </ul>
          <div v-if="error || more" class="space-y-2 border-t border-line p-2">
            <p v-if="error" class="p-2 text-danger" role="alert">
              {{ failureText(error) }}
            </p>
            <UButton
              v-if="more"
              color="neutral"
              variant="ghost"
              block
              :loading="loadingMore"
              @click="showMore"
              >{{ t("list.more") }}</UButton
            >
          </div>
        </template>
      </div>
    </div>
    <div class="min-w-0 flex-1 lg:py-8">
      <template v-if="besideOpen">
        <UButton
          :to="{ name: list, query: route.query }"
          color="neutral"
          variant="ghost"
          icon="i-lucide-arrow-left"
          class="mb-4 lg:hidden"
          >{{ t("list.back") }}</UButton
        >
        <slot />
      </template>
      <p v-else class="mt-14 text-muted max-lg:hidden">{{ texts.choose }}</p>
    </div>
  </div>
</template>
