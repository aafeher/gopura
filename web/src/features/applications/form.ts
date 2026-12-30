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
type Algorithm =
  components["schemas"]["ApplicationDetails"]["signatureAlgorithm"];

/** What the form of an application holds. */
export interface Settings {
  name: Texts;
  description: Texts;
  url: string;
  /** One address in each line. */
  redirects: string;
  owner: Manager | undefined;
  pkce: boolean;
  signatureAlgorithm: Algorithm;
}

/** What the form of a role holds. */
export interface RoleTexts {
  key: string;
  name: Texts;
  description: Texts;
}

export const newSettings = (): Settings => ({
  name: {},
  description: {},
  url: "",
  redirects: "",
  owner: undefined,
  pkce: true,
  signatureAlgorithm: "ES256",
});
export const newRole = (): RoleTexts => ({
  key: "",
  name: {},
  description: {},
});

export const settingsOf = (application: Details): Settings => ({
  name: { ...application.name },
  description: { ...application.description },
  url: application.url,
  redirects: application.redirectUris.join("\n"),
  owner: application.owner,
  pkce: application.pkce,
  signatureAlgorithm: application.signatureAlgorithm,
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
  redirectUris: [
    ...new Set(
      settings.redirects
        .split("\n")
        .map((line) => line.trim())
        .filter(Boolean),
    ),
  ],
  ...(settings.owner && { ownerId: settings.owner.id }),
  pkce: settings.pkce,
  signatureAlgorithm: settings.signatureAlgorithm,
});

export const roleBody = (role: RoleTexts) => ({
  key: role.key.trim(),
  ...textsBody(role),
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
export const emptySettings = (
  body: ReturnType<typeof settingsBody>,
): string[] => [
  ...emptyTexts(body),
  ...(body.url ? [] : ["url"]),
  ...(body.redirectUris.length > 0 ? [] : ["redirectUris"]),
];

/** The fields that the portal refused, such as "roles[0].key". */
function refused(error: unknown): string[] {
  if (!(error instanceof RequestFailed)) return [];
  if (error.problem.code === "application.key_taken") return ["key"];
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
  /** Somebody else has the key. */
  const taken = computed(() =>
    error.value instanceof RequestFailed &&
    error.value.problem.code === "application.key_taken"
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
