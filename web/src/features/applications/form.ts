import { computed, nextTick, ref, type Ref, watch } from "vue";
import type { ComponentPublicInstance } from "vue";

import { RequestFailed } from "../../api/client";
import type { components } from "../../api/generated/schema";
import { defaultLanguage, failureText } from "../../i18n";
import { focusMistake, useSubmission } from "../../shell/submission";
import { useChanges } from "../../shell/unsaved";
import type { Manager } from "../people/queries";
import type { Details } from "./queries";

type Texts = Record<string, string>;
type Connection = Details["connection"];
type Algorithm =
  components["schemas"]["ApplicationDetails"]["signatureAlgorithm"];

/** What the form of an application holds. */
export interface Settings {
  /** It is chosen once, and never changes. */
  connection: Connection;
  name: Texts;
  description: Texts;
  url: string;
  /** The name with which the application introduces itself. Only for SAML. */
  entityId: string;
  /** One address in each line. */
  redirects: string;
  /** Where the application hears that a session has ended. Empty if it has no such address. Only for OIDC. */
  logoutUrl: string;
  owner: Manager | undefined;
  pkce: boolean;
  signatureAlgorithm: Algorithm;
  /** The months from one review to the next. 0 means no reviews. */
  reviewMonths: 0 | NonNullable<Details["reviewMonths"]>;
}

type Role = Details["roles"][number];

/** What the form holds about one who decides. */
export interface StepValues {
  kind: Role["approvers"][number]["kind"];
  /** Only for the kind "person". */
  person: Manager | undefined;
}

/** What the form of a role holds. */
export interface RoleValues {
  key: string;
  name: Texts;
  description: Texts;
  /** Who decides, one after the other. There is at least one. */
  steps: StepValues[];
  /** As it was typed. Empty means no limit. */
  maxDays: string;
  requestable: boolean;
  critical: boolean;
}

export const newSettings = (): Settings => ({
  connection: "oidc",
  name: {},
  description: {},
  url: "",
  entityId: "",
  redirects: "",
  logoutUrl: "",
  owner: undefined,
  pkce: true,
  signatureAlgorithm: "ES256",
  reviewMonths: 12,
});
export const newStep = (): StepValues => ({
  kind: "manager",
  person: undefined,
});
export const newRole = (): RoleValues => ({
  key: "",
  name: {},
  description: {},
  steps: [newStep()],
  maxDays: "",
  requestable: true,
  critical: false,
});
export const roleValuesOf = (role: Role): RoleValues => ({
  key: role.key,
  name: { ...role.name },
  description: { ...role.description },
  steps: role.approvers.map(({ kind, person }) => ({ kind, person })),
  maxDays: role.maxDays === undefined ? "" : String(role.maxDays),
  requestable: role.requestable,
  critical: role.critical,
});

export const settingsOf = (application: Details): Settings => ({
  connection: application.connection,
  name: { ...application.name },
  description: { ...application.description },
  url: application.url,
  entityId: application.entityId ?? "",
  redirects: application.redirectUris.join("\n"),
  logoutUrl: application.logoutUrl ?? "",
  owner: application.owner,
  pkce: application.pkce,
  signatureAlgorithm: application.signatureAlgorithm,
  reviewMonths: application.reviewMonths ?? 0,
});

/** Without empty texts, and without signs that nobody sees. A description can have several lines. */
function cleaned(texts: Texts, lines: boolean): Texts {
  const invisible = lines ? /[^\P{Cc}\n]/gu : /\p{Cc}/gu;
  return Object.fromEntries(
    Object.entries(texts)
      .map(([tag, text]) => [tag, text.replaceAll(invisible, " ").trim()])
      .filter(([, text]) => text),
  ) as Texts;
}

export const textsBody = ({
  name,
  description,
}: Pick<Settings, "name" | "description">) => ({
  name: cleaned(name, false),
  description: cleaned(description, true),
});

export const settingsBody = (settings: Settings) => ({
  ...textsBody(settings),
  url: settings.url.trim(),
  ...(settings.connection === "saml" &&
    settings.entityId.trim() && { entityId: settings.entityId.trim() }),
  redirectUris:
    settings.connection === "manual"
      ? []
      : [
          ...new Set(
            settings.redirects
              .split("\n")
              .map((line) => line.trim())
              .filter(Boolean),
          ),
        ],
  ...(settings.connection === "oidc" &&
    settings.logoutUrl.trim() && { logoutUrl: settings.logoutUrl.trim() }),
  ...(settings.owner && { ownerId: settings.owner.id }),
  pkce: settings.pkce,
  signatureAlgorithm: settings.signatureAlgorithm,
  ...(settings.reviewMonths && { reviewMonths: settings.reviewMonths }),
});

export const roleSettingsBody = (role: RoleValues) => ({
  ...textsBody(role),
  approvers: role.steps.map(({ kind, person }) => ({
    kind,
    ...(kind === "person" && person && { personId: person.id }),
  })),
  ...(role.maxDays.trim() && { maxDays: Number(role.maxDays) }),
  requestable: role.requestable,
  critical: role.critical,
});
export const roleBody = (role: RoleValues) => ({
  key: role.key.trim(),
  ...roleSettingsBody(role),
});

/** The names of the fields that must not stay empty, but are. */
export function emptyTexts(body: ReturnType<typeof textsBody>): string[] {
  const tag = defaultLanguage();
  return [
    ...(body.name[tag] ? [] : ["name"]),
    // A text in another language falls back to this one.
    ...(Object.keys(body.description).length > 0 && !body.description[tag]
      ? ["description"]
      : []),
  ];
}
/** The same for a role, with what cannot be sent at all. */
export const wrongRole = (body: ReturnType<typeof roleBody>): string[] => [
  ...(body.key ? [] : ["key"]),
  ...emptyTexts(body),
  ...body.approvers.flatMap(({ kind, personId }, at) =>
    kind === "person" && !personId ? [`approvers[${String(at)}].personId`] : [],
  ),
  ...(body.maxDays === undefined || Number.isSafeInteger(body.maxDays)
    ? []
    : ["maxDays"]),
];
export const emptySettings = (
  body: ReturnType<typeof settingsBody>,
  connection: Connection,
): string[] => [
  ...emptyTexts(body),
  ...(body.url ? [] : ["url"]),
  ...(body.entityId || connection !== "saml" ? [] : ["entityId"]),
  ...(body.redirectUris.length > 0 || connection === "manual"
    ? []
    : ["redirectUris"]),
];

/** What another application has already, by the code of the error. */
const takenFields: Record<string, string> = {
  "application.key_taken": "key",
  "application.entity_id_taken": "entityId",
};

/** The fields that the portal refused, such as "roles[0].key". */
function refused(error: unknown): string[] {
  if (!(error instanceof RequestFailed)) return [];
  const taken = takenFields[error.problem.code];
  if (taken) return [taken];
  return (error.problem.errors ?? []).map(({ location }) =>
    location
      .replace(/^body\./, "")
      .replace(/^redirectUris\[.*/, "redirectUris"),
  );
}

/**
 * Sends a form. What is empty is found here, so that everything that is missing is said at once. All other rules are known
 * to the portal alone.
 */
export function useForm(
  error: Ref<unknown>,
  reset: () => void,
  changed: () => boolean,
) {
  /** The form, or the component around it. */
  const form = ref<HTMLElement | ComponentPublicInstance>();
  const element = computed(() =>
    form.value && "$el" in form.value
      ? (form.value.$el as HTMLElement)
      : form.value,
  );
  const submission = useSubmission(element, changed);
  const empty = ref<string[]>([]);
  const wrong = computed(
    () => new Set([...empty.value, ...refused(error.value)]),
  );
  const general = computed(() =>
    error.value && refused(error.value).length === 0
      ? failureText(error.value)
      : "",
  );
  /** Another application has the key, or the entity ID. */
  const taken = computed(() =>
    error.value instanceof RequestFailed &&
    error.value.problem.code in takenFields
      ? failureText(error.value)
      : "",
  );
  /** Nothing is wrong any more, as far as anybody knows. */
  function forget(): void {
    empty.value = [];
    reset();
  }
  async function submit<T>(
    missing: string[],
    request: () => Promise<T>,
    done: (result: T) => unknown,
    failed: () => string,
  ): Promise<void> {
    forget();
    empty.value = missing;
    if (missing.length === 0) return submission(request, done, failed);
    await nextTick();
    focusMistake(element.value);
  }
  return { form, element, wrong, general, taken, forget, submit };
}

/**
 * Fills a form with what is stored, also when something newer arrives, until somebody has typed something. Returns the
 * version that the form began with: if somebody else changes the application now, the portal refuses to overwrite that.
 * "body" is what the form would send.
 */
export function useStored<Values extends object>(
  wanted: Ref<Values>,
  stored: () => { version: string; values: Values } | undefined,
  body: (values: Values) => unknown,
) {
  const { changed, begin: beginChanges } = useChanges(() => body(wanted.value));
  let version = "";
  let begin = "";
  watch(
    stored,
    (now) => {
      if (!now || (version && JSON.stringify(wanted.value) !== begin)) return;
      version = now.version;
      wanted.value = now.values;
      begin = JSON.stringify(wanted.value);
      beginChanges();
    },
    { immediate: true },
  );
  return { version: () => version, changed };
}
