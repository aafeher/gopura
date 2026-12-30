import { t } from "../i18n";
import { isAdministrator } from "../session";

/** The pages that the navigation, the command palette and the shortcuts offer. */
const all = [
  {
    name: "home",
    title: () => t("home.title"),
    icon: "i-lucide-house",
    keys: ["G", "H"],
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
    name: "settings",
    title: () => t("settings.title"),
    icon: "i-lucide-settings",
    keys: undefined,
  },
] as const;

/** Those that this person may open. */
export const destinations = () =>
  all.filter((page) => !("administrator" in page) || isAdministrator());
