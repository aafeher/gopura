import { nextTick, watchEffect } from "vue";
import { createRouter, createWebHistory } from "vue-router";

import HomePage from "./features/home/HomePage.vue";
import SettingsPage from "./features/settings/SettingsPage.vue";
import { t } from "./i18n";
import NotFoundPage from "./shell/NotFoundPage.vue";

declare module "vue-router" {
  interface RouteMeta {
    title: () => string;
  }
}

export const router = createRouter({
  history: createWebHistory(),
  // eslint-disable-next-line @typescript-eslint/no-deprecated -- What replaces it is still experimental.
  scrollBehavior: (to, _, saved) =>
    saved ?? (to.hash ? { el: to.hash } : { top: 0 }),
  routes: [
    {
      path: "/",
      name: "home",
      component: HomePage,
      meta: { title: () => t("home.title") },
    },
    {
      path: "/settings",
      name: "settings",
      component: SettingsPage,
      meta: { title: () => t("settings.title") },
    },
    {
      path: "/:path(.*)*",
      name: "not-found",
      component: NotFoundPage,
      meta: { title: () => t("notFound.title") },
    },
  ],
});

watchEffect(() => {
  // Before the first page is known there is no title.
  const title = router.currentRoute.value.meta.title as
    (() => string) | undefined;
  if (title) document.title = [title(), "Gopura"].join(" – ");
});

router.afterEach((to, from, failure) => {
  // Not after loading, and not for a jump within the page.
  if (failure || from.matched.length === 0 || to.path === from.path) return;
  void nextTick(() => {
    document.querySelector<HTMLElement>("h1")?.focus();
  });
});
