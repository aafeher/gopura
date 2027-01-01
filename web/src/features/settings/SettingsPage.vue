<script setup lang="ts">
import URadioGroup from "@nuxt/ui/components/RadioGroup.vue";
import USwitch from "@nuxt/ui/components/Switch.vue";
import { computed, useTemplateRef, watch } from "vue";
import { useRoute } from "vue-router";

import { language, languageNames, t } from "../../i18n";
import {
  type LanguageChoice,
  type Theme,
  usePreferences,
} from "../../preferences";
import PageTitle from "../../shell/PageTitle.vue";
import DeputySection from "./DeputySection.vue";
import SignInSecurity from "./SignInSecurity.vue";

const preferences = usePreferences();
const route = useRoute();

const content = useTemplateRef<HTMLElement>("content");
// The library copies each label into an attribute once, and a screen reader would go on in the old language. Without the
// copy the label itself counts.
watch(
  language,
  () => {
    for (const control of content.value?.querySelectorAll(
      "[role=radio][aria-label], [role=switch][aria-label]",
    ) ?? [])
      control.removeAttribute("aria-label");
  },
  { flush: "post" },
);

const sections = computed(() => [
  { id: "security", title: t("settings.security.title") },
  { id: "deputy", title: t("settings.deputy.title") },
  { id: "theme", title: t("settings.theme.title") },
  { id: "language", title: t("settings.language.title") },
  { id: "keyboard", title: t("settings.keyboard.title") },
]);
const themes = computed(() => [
  { value: "system", label: t("settings.theme.system") },
  { value: "dark", label: t("settings.theme.dark") },
  { value: "light", label: t("settings.theme.light") },
]);
const languages = computed(() => [
  { value: "browser", label: t("settings.language.browser"), lang: undefined },
  ...languageNames.map(([value, label]) => ({ value, label, lang: value })),
]);
</script>

<template>
  <PageTitle :text="t('settings.title')" />
  <p class="mt-2 text-muted">{{ t("settings.description") }}</p>
  <div class="mt-8 lg:flex lg:gap-12">
    <nav
      :aria-label="t('settings.sections')"
      class="sticky top-8 hidden w-40 shrink-0 self-start lg:block"
    >
      <ul class="space-y-1 border-s border-line">
        <li v-for="{ id, title } in sections" :key="id">
          <RouterLink
            v-slot="{ href, navigate }"
            :to="{ name: 'settings', hash: `#${id}` }"
            custom
          >
            <a
              :href="href"
              :aria-current="route.hash === `#${id}` ? 'location' : undefined"
              class="block px-4 py-2 text-muted hover:text-fg aria-[current=location]:text-accent"
              @click="navigate"
              >{{ title }}</a
            >
          </RouterLink>
        </li>
      </ul>
    </nav>
    <div ref="content" class="max-w-160 flex-1 space-y-4">
      <SignInSecurity />
      <DeputySection />
      <section
        id="theme"
        class="scroll-mt-8 rounded-card border border-line bg-surface p-4 rail:p-6"
      >
        <h2 id="theme-title" class="mb-2 text-16 font-semibold">
          {{ t("settings.theme.title") }}
        </h2>
        <URadioGroup
          :model-value="preferences.theme"
          :items="themes"
          aria-labelledby="theme-title"
          @update:model-value="preferences.setTheme($event as Theme)"
        />
      </section>
      <section
        id="language"
        class="scroll-mt-8 rounded-card border border-line bg-surface p-4 rail:p-6"
      >
        <h2 id="language-title" class="mb-2 text-16 font-semibold">
          {{ t("settings.language.title") }}
        </h2>
        <URadioGroup
          :model-value="preferences.language"
          :items="languages"
          aria-labelledby="language-title"
          @update:model-value="
            preferences.chooseLanguage($event as LanguageChoice)
          "
        >
          <template #label="{ item }">
            <span :lang="item.lang">{{ item.label }}</span>
          </template>
        </URadioGroup>
        <p role="alert" class="text-danger">
          <span v-if="preferences.languageFailed" class="mt-3 block">{{
            t("settings.language.failed")
          }}</span>
        </p>
      </section>
      <section
        id="keyboard"
        class="scroll-mt-8 rounded-card border border-line bg-surface p-4 rail:p-6"
      >
        <h2 class="mb-4 text-16 font-semibold">
          {{ t("settings.keyboard.title") }}
        </h2>
        <USwitch
          :model-value="preferences.singleKeys"
          :label="t('settings.keyboard.singleKeys')"
          :description="t('settings.keyboard.description')"
          @update:model-value="preferences.setSingleKeys($event)"
        />
      </section>
      <p class="text-muted">
        {{ t("settings.licenses.text") }}
        <a
          href="/licenses.txt"
          class="text-accent underline underline-offset-4"
          >{{ t("settings.licenses.link") }}</a
        >
      </p>
    </div>
  </div>
</template>
