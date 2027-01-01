<script setup lang="ts">
import UIcon from "@nuxt/ui/components/Icon.vue";

import type { components } from "../api/generated/schema";
import { t, textOf } from "../i18n";

/** Why somebody cannot get a role: the roles that they have and that exclude it, each with the reason. */
type Excluded = components["schemas"]["ExcludedBy"];
defineProps<{
  roles: Excluded[];
  /** What it means, for a role with this name. */
  text: (role: string) => string;
}>();
const nameOf = ({ role }: Excluded): string =>
  t("request.roleTitle", {
    application: textOf(role.application.name),
    role: textOf(role.name),
  });
</script>

<template>
  <ul class="space-y-3">
    <li
      v-for="one in roles"
      :key="one.role.id"
      class="flex items-start gap-2 wrap-anywhere"
    >
      <UIcon
        name="i-lucide-triangle-alert"
        class="mt-0.5 size-4 shrink-0 text-warning"
      />
      <div>
        <p>{{ text(nameOf(one)) }}</p>
        <p class="mt-1 whitespace-pre-line text-muted">{{ one.reason }}</p>
      </div>
    </li>
  </ul>
</template>
