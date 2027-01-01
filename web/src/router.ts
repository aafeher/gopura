import { watchEffect } from "vue";
import { createRouter, createWebHistory } from "vue-router";

import AccessPage from "./features/access/AccessPage.vue";
import RequestPage from "./features/access/RequestPage.vue";
import RequestRole from "./features/access/RequestRole.vue";
import AddApplication from "./features/applications/AddApplication.vue";
import AddExclusion from "./features/applications/AddExclusion.vue";
import ApplicationDetail from "./features/applications/ApplicationDetail.vue";
import ApplicationsPage from "./features/applications/ApplicationsPage.vue";
import EditApplication from "./features/applications/EditApplication.vue";
import RolePage from "./features/applications/RolePage.vue";
import ApprovalDetail from "./features/approvals/ApprovalDetail.vue";
import ApprovalsPage from "./features/approvals/ApprovalsPage.vue";
import HomePage from "./features/home/HomePage.vue";
import LogEntry from "./features/log/LogEntry.vue";
import LogPage from "./features/log/LogPage.vue";
import EditPerson from "./features/people/EditPerson.vue";
import InvitePerson from "./features/people/InvitePerson.vue";
import PeoplePage from "./features/people/PeoplePage.vue";
import PersonDetail from "./features/people/PersonDetail.vue";
import ReviewDetail from "./features/reviews/ReviewDetail.vue";
import ReviewsPage from "./features/reviews/ReviewsPage.vue";
import ReportPage from "./features/report/ReportPage.vue";
import SettingsPage from "./features/settings/SettingsPage.vue";
import StatusPage from "./features/status/StatusPage.vue";
import SignedOutPage from "./features/sign-in/SignedOutPage.vue";
import SignInFailedPage from "./features/sign-in/SignInFailedPage.vue";
import TasksPage from "./features/tasks/TasksPage.vue";
import { t } from "./i18n";
import { isAdministrator, session } from "./session";
import { focusTitle } from "./shell/focus";
import NotFoundPage from "./shell/NotFoundPage.vue";
import { mayLeave } from "./shell/unsaved";
import { returnToPage } from "./storage";

declare module "vue-router" {
  interface RouteMeta {
    title: () => string;
    /** Also for people who are not signed in. Such a page appears without the navigation. */
    public?: true;
    /** Only for administrators. */
    administrator?: true;
  }
}

returnToPage();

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
      path: "/request",
      component: RequestPage,
      meta: { title: () => t("request.title") },
      children: [
        { path: "", name: "request", components: {} },
        { path: ":id", name: "request-role", component: RequestRole },
      ],
    },
    {
      path: "/access",
      name: "access",
      component: AccessPage,
      meta: { title: () => t("access.title") },
    },
    {
      path: "/approvals",
      component: ApprovalsPage,
      meta: { title: () => t("approvals.title") },
      children: [
        { path: "", name: "approvals", components: {} },
        { path: ":id", name: "approval", component: ApprovalDetail },
      ],
    },
    {
      path: "/reviews",
      component: ReviewsPage,
      meta: { title: () => t("reviews.title") },
      children: [
        { path: "", name: "reviews", components: {} },
        { path: ":id", name: "review", component: ReviewDetail },
      ],
    },
    {
      path: "/tasks",
      name: "tasks",
      component: TasksPage,
      meta: { title: () => t("tasks.title") },
    },
    {
      path: "/people",
      component: PeoplePage,
      meta: { title: () => t("people.title"), administrator: true },
      children: [
        // Nobody is chosen: only the list.
        { path: "", name: "people", components: {} },
        {
          path: "invite",
          name: "invite-person",
          component: InvitePerson,
          meta: { title: () => t("people.invite.title") },
        },
        { path: ":id", name: "person", component: PersonDetail },
        {
          path: ":id/edit",
          name: "edit-person",
          component: EditPerson,
          meta: { title: () => t("people.edit.action") },
        },
      ],
    },
    {
      path: "/applications",
      component: ApplicationsPage,
      meta: { title: () => t("applications.title"), administrator: true },
      children: [
        { path: "", name: "applications", components: {} },
        {
          path: "add",
          name: "add-application",
          component: AddApplication,
          meta: { title: () => t("applications.add.title") },
        },
        { path: ":id", name: "application", component: ApplicationDetail },
        {
          path: ":id/edit",
          name: "edit-application",
          component: EditApplication,
          meta: { title: () => t("applications.edit.action") },
        },
        {
          path: ":id/roles/add",
          name: "add-role",
          component: RolePage,
          meta: { title: () => t("applications.roles.add") },
        },
        {
          path: ":id/roles/:role",
          name: "edit-role",
          component: RolePage,
          meta: { title: () => t("applications.roles.edit") },
        },
        {
          path: ":id/exclusions/add",
          name: "add-exclusion",
          component: AddExclusion,
          meta: { title: () => t("applications.exclusions.addTitle") },
        },
      ],
    },
    {
      path: "/log",
      component: LogPage,
      meta: { title: () => t("log.title"), administrator: true },
      children: [
        { path: "", name: "log", components: {} },
        { path: ":id", name: "log-entry", component: LogEntry },
      ],
    },
    {
      path: "/report",
      name: "report",
      component: ReportPage,
      meta: { title: () => t("report.title"), administrator: true },
    },
    {
      path: "/status",
      name: "status",
      component: StatusPage,
      meta: { title: () => t("status.title"), administrator: true },
    },
    {
      path: "/settings",
      name: "settings",
      component: SettingsPage,
      meta: { title: () => t("settings.title") },
    },
    {
      path: "/signed-out",
      name: "signed-out",
      component: SignedOutPage,
      meta: { title: () => t("signedOut.title"), public: true },
    },
    {
      path: "/sign-in-failed",
      name: "sign-in-failed",
      component: SignInFailedPage,
      meta: { title: () => t("signIn.failed.title"), public: true },
    },
    {
      path: "/:path(.*)*",
      name: "not-found",
      component: NotFoundPage,
      meta: { title: () => t("notFound.title") },
    },
  ],
});

/** The title of what stands in the place of a page: see App.vue. */
function replacedTitle(): string | undefined {
  if (session.value.state === "ended") return t("sessionEnded.title");
  if (session.value.state === "failed") return t("start.failed.title");
  if (router.currentRoute.value.meta.administrator && !isAdministrator())
    return session.value.state === "open" ? t("notAllowed.title") : undefined;
  return undefined;
}

watchEffect(() => {
  // Before the first page is known there is no title.
  const { meta } = router.currentRoute.value;
  const title = meta.title as (() => string) | undefined;
  if (!title) return;
  document.title = [
    (meta.public ? undefined : replacedTitle()) ?? title(),
    "Gopura",
  ].join(" – ");
});

// The search beside a form changes the address too, but leaves the form as it is.
router.beforeEach((to, from) => to.path === from.path || mayLeave());

router.afterEach((to, from, failure) => {
  // Not after loading, and not for a jump within the page.
  if (failure || from.matched.length === 0 || to.path === from.path) return;
  focusTitle();
});
