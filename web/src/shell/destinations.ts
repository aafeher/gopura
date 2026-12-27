import { t } from "../i18n";

/** The pages that the navigation, the command palette and the shortcuts offer. */
export const destinations = [
  {
    name: "home",
    title: () => t("home.title"),
    icon: "i-lucide-house",
    keys: ["G", "H"],
  },
  {
    name: "settings",
    title: () => t("settings.title"),
    icon: "i-lucide-settings",
    keys: undefined,
  },
] as const;
