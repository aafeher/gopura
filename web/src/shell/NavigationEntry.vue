<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";
import ULink from "@nuxt/ui/components/Link.vue";
import UTooltip from "@nuxt/ui/components/Tooltip.vue";

import { useRoute, useRouter } from "vue-router";

import { usePreferences } from "../preferences";
import { isSingleKey } from "./shortcuts";
import ShortcutKeys from "./ShortcutKeys.vue";

/** An entry of the navigation: a link with "to", otherwise a button. */
const { keys, to } = defineProps<{
  label: string;
  icon: string;
  to?: { name: string };
  keys?: readonly string[];
}>();
const preferences = usePreferences();
const route = useRoute();
const router = useRouter();
/** Also on the pages below the one of the entry, such as a person in the list of people. */
const active = () =>
  to !== undefined && router.resolve(to).matched[0] === route.matched[0];
const works = () => keys && (preferences.singleKeys || !isSingleKey({ keys }));
</script>

<template>
  <UTooltip :content="{ side: 'right' }">
    <ULink
      :to="to"
      raw
      type="button"
      :active="active()"
      :aria-current="active() ? 'page' : undefined"
      :aria-label="label"
      class="flex size-11 items-center justify-center rounded-control transition-colors"
      active-class="bg-raised text-accent"
      inactive-class="text-muted hover:bg-raised-hover hover:text-fg"
    >
      <UIcon :name="icon" class="size-5" />
    </ULink>
    <template #content>
      <span>{{ label }}</span>
      <ShortcutKeys v-if="keys && works()" :keys="keys" />
    </template>
  </UTooltip>
</template>
