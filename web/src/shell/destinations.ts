import { t } from "../i18n";
import { isAdministrator } from "../session";

/**
 * The pages that the navigation, the command palette and the shortcuts offer. A phone has room for a few. There the account
 * has those with "inMenu".
 */
const all = [
  {
    name: "home",
    title: () => t("home.title"),
    icon: "i-lucide-house",
    keys: ["G", "H"],
    go: () => t("shortcuts.goHome"),
  },
  {
    name: "request",
    title: () => t("request.title"),
    icon: "i-lucide-circle-plus",
    keys: ["G", "R"],
    go: () => t("shortcuts.goRequest"),
  },
  {
    name: "access",
    title: () => t("access.title"),
    icon: "i-lucide-badge-check",
    keys: ["G", "M"],
    go: () => t("shortcuts.goAccess"),
  },
  {
    name: "approvals",
    title: () => t("approvals.title"),
    icon: "i-lucide-inbox",
    keys: ["G", "A"],
    go: () => t("shortcuts.goApprovals"),
  },
  {
    name: "reviews",
    title: () => t("reviews.title"),
    icon: "i-lucide-list-checks",
    keys: ["G", "V"],
    go: () => t("shortcuts.goReviews"),
    inMenu: true,
  },
  {
    name: "tasks",
    title: () => t("tasks.title"),
    icon: "i-lucide-clipboard-check",
    keys: ["G", "T"],
    go: () => t("shortcuts.goTasks"),
    inMenu: true,
  },
  {
    name: "people",
    title: () => t("people.title"),
    icon: "i-lucide-users",
    keys: undefined,
    administrator: true,
    inMenu: true,
  },
  {
    name: "applications",
    title: () => t("applications.title"),
    icon: "i-lucide-layout-grid",
    keys: undefined,
    administrator: true,
    inMenu: true,
  },
  {
    name: "log",
    title: () => t("log.title"),
    icon: "i-lucide-scroll-text",
    keys: undefined,
    administrator: true,
    inMenu: true,
  },
  {
    name: "report",
    title: () => t("report.title"),
    icon: "i-lucide-file-check",
    keys: undefined,
    administrator: true,
    inMenu: true,
  },
  {
    name: "status",
    title: () => t("status.title"),
    icon: "i-lucide-activity",
    keys: undefined,
    administrator: true,
    inMenu: true,
  },
  {
    name: "settings",
    title: () => t("settings.title"),
    icon: "i-lucide-settings",
    keys: undefined,
    inMenu: true,
  },
] as const;

/** Those that this person may open. */
export const destinations = () =>
  all.filter((page) => !("administrator" in page) || isAdministrator());
