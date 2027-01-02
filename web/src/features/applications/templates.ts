import { defaultLanguage, type TextKey, textsIn } from "../../i18n";
import { newRole, newStep, type RoleValues } from "./form";

interface TemplateRole {
  key: string;
  called: TextKey;
  help: TextKey;
  /** It can change who has which rights, so a request has two steps. */
  critical?: true;
}

const administrator: TemplateRole = {
  key: "admin",
  called: "applications.templates.administrator",
  help: "applications.templates.administratorHelp",
  critical: true,
};

/** The roles that many applications have, with the settings that suit them. */
export const templates: { called: TextKey; roles: TemplateRole[] }[] = [
  {
    called: "applications.templates.levels",
    roles: [
      {
        key: "viewer",
        called: "applications.templates.viewer",
        help: "applications.templates.viewerHelp",
      },
      {
        key: "editor",
        called: "applications.templates.editor",
        help: "applications.templates.editorHelp",
      },
      administrator,
    ],
  },
  {
    called: "applications.templates.simple",
    roles: [
      {
        key: "user",
        called: "applications.templates.user",
        help: "applications.templates.userHelp",
      },
      administrator,
    ],
  },
];

/** The roles of a template, with texts in these languages and in the one that every text needs. */
export async function rolesOf(
  roles: TemplateRole[],
  languages: string[],
): Promise<RoleValues[]> {
  const texts = await textsIn([...new Set([defaultLanguage(), ...languages])]);
  return roles.map(({ key, called, help, critical = false }) => ({
    ...newRole(),
    key,
    name: texts(called),
    description: texts(help),
    critical,
    steps: critical
      ? [newStep(), { kind: "application_owner", person: undefined }]
      : [newStep()],
  }));
}
