import { t } from "../i18n";
import { isAdministrator } from "../session";

/** The pages that the navigation, the command palette and the shortcuts offer. */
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
    name: "people",
    title: () => t("people.title"),
    icon: "i-lucide-users",
    keys: undefined,
    administrator: true,
  },
  {
    name: "applications",
    title: () => t("applications.title"),
    icon: "i-lucide-layout-grid",
    keys: undefined,
    administrator: true,
  },
  {
    name: "log",
    title: () => t("log.title"),
    icon: "i-lucide-scroll-text",
    keys: undefined,
    administrator: true,
  },
  {
    name: "status",
    title: () => t("status.title"),
    icon: "i-lucide-activity",
    keys: undefined,
    administrator: true,
  },
  {
    name: "settings",
    title: () => t("settings.title"),
    icon: "i-lucide-settings",
    keys: undefined,
  },
] as const;

/** Those that this person may open. */
export const destinations = () =>
  all.filter((page) => !("administrator" in page) || isAdministrator());
