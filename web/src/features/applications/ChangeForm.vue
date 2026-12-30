<script setup lang="ts">
import UButton from "@nuxt/ui/components/Button.vue";
import USkeleton from "@nuxt/ui/components/Skeleton.vue";
import { useRoute } from "vue-router";

import { failureText, t } from "../../i18n";
import { useShortcuts } from "../../shell/shortcuts";

/** A form that changes something of an application that exists: the frame around its fields. */
const { action } = defineProps<{
  title: string;
  /** What the button does. */
  action: string;
  /** Whether the application is there. */
  ready: boolean;
  /** Why it is not. */
  missing: unknown;
  /** What went wrong, if it is not about one field. */
  general: string;
  saving: boolean;
}>();
const emit = defineEmits<{ again: []; save: [] }>();
const route = useRoute();

useShortcuts([
  {
    keys: ["mod", "Enter"],
    description: () => action,
    run: () => {
      emit("save");
    },
  },
]);
</script>

<template>
  <section
    class="max-w-160 rounded-card border border-line bg-surface p-4 rail:p-6"
  >
    <h2
      tabindex="-1"
      data-title
      class="text-18 font-semibold wrap-anywhere outline-none"
    >
      {{ title }}
    </h2>
    <div v-if="missing && !ready" class="mt-2" role="alert">
      <p class="mb-4 text-danger">{{ failureText(missing) }}</p>
      <UButton color="neutral" variant="outline" @click="emit('again')">{{
        t("list.again")
      }}</UButton>
    </div>
    <div v-else-if="!ready" aria-hidden="true" class="mt-6 space-y-5">
      <USkeleton v-for="row in 3" :key="row" class="h-10 w-full" />
    </div>
    <form
      v-else
      class="mt-6 grid grid-cols-1 gap-4 rail:grid-cols-2"
      novalidate
      autocomplete="off"
      @submit.prevent="emit('save')"
    >
      <slot />
      <p v-if="general" class="text-danger rail:col-span-2" role="alert">
        {{ general }}
      </p>
      <div class="flex flex-wrap gap-2 rail:col-span-2">
        <UButton type="submit" :loading="saving">{{ action }}</UButton>
        <UButton
          :to="{
            name: 'application',
            params: { id: route.params['id'] },
            query: route.query,
          }"
          color="neutral"
          variant="ghost"
          >{{ t("confirm.cancel") }}</UButton
        >
      </div>
    </form>
  </section>
</template>
