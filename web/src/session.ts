import { readonly, ref, shallowRef } from "vue";

import { api } from "./api/client";
import type { components, operations } from "./api/generated/schema";
import { errorText, language, t } from "./i18n";
import { forgetDraft, forgetPage, rememberPage, rememberTask } from "./storage";

/** What the person has chosen, on whatever device. Missing if nothing was chosen. */
export type Settings = Pick<
  components["schemas"]["CurrentSession"],
  "language" | "theme"
>;

type Session =
  | { state: "unknown" }
  | {
      state: "open";
      personId: string;
      displayName: string;
      administrator: boolean;
      auditor: boolean;
    }
  | { state: "ended" }
  | { state: "failed"; reason: string };

const current = ref<Session>({ state: "unknown" });
const leaving = ref(false);
const answered = shallowRef<Settings>({});
/** The person whose content this page has shown. */
let person: string | undefined;

/** Who is signed in, as far as this page knows. */
export const session = readonly(current);
/** What the portal knew when it was last asked who is signed in. */
export const storedSettings = readonly(answered);
/** True while a sign-out is running. */
export const signingOut = readonly(leaving);

// Every call can find out that the session is over.
api.use({
  onResponse({ response }) {
    if (
      response.status === 401 &&
      current.value.state === "open" &&
      !leaving.value
    )
      current.value = { state: "ended" };
  },
});

/** Who a page is for, if not for everybody. Administrators may open what auditors may. */
export type Only = "administrator" | "auditor";

/** Whether the person may open such a page. The API decides, this is only for what the interface offers. */
export const mayOpen = (only: Only | undefined): boolean =>
  !only ||
  (current.value.state === "open" &&
    (current.value.administrator || current.value[only]));

const signInPage = () =>
  `/api/v1/sign-in?${new URLSearchParams({ language: language() })}`;

/** Leads to the sign-in page, and afterwards back to the remembered page. */
export function signIn(): void {
  location.assign(signInPage());
}

/** What a person changes on the pages of the sign-in. */
export type Task = NonNullable<
  NonNullable<operations["begin-sign-in"]["parameters"]["query"]>["task"]
>;

/** Leads to the page for a task, and afterwards back to the settings, which say how it ended. */
export function startTask(task: Task): void {
  rememberTask(task);
  location.assign(`${signInPage()}&${new URLSearchParams({ task })}`);
}

/** Leads to the sign-in page, and afterwards back to this one. */
export function signInAndReturn(): void {
  rememberPage();
  signIn();
}

/**
 * Leads to the sign-in page, which asks for everything although the person is signed in, and afterwards back to this page.
 * The hash leads to a place in it.
 */
export function proveAndReturn(hash?: string): void {
  rememberPage(hash);
  prove();
}

/** The same once more, after it failed. */
export function prove(): void {
  location.assign(`${signInPage()}&${new URLSearchParams({ again: "true" })}`);
}

function open(found: components["schemas"]["CurrentSession"]): void {
  if (person !== undefined && person !== found.personId) {
    // Somebody else signed in, in another tab. Nothing of the first person may stay, not even an unsaved form.
    current.value = { state: "unknown" };
    location.reload();
    return;
  }
  person = found.personId;
  current.value = {
    state: "open",
    personId: found.personId,
    displayName: found.displayName,
    administrator: found.administrator,
    auditor: found.auditor,
  };
  answered.value = {
    ...(found.language && { language: found.language }),
    ...(found.theme && { theme: found.theme }),
  };
}

/** lookAgain drops the answers that are on their way, because they may not know the latest change. */
function outdateLooks(): void {
  if (current.value.state === "open") current.value = { ...current.value };
}

/** Stores what the person has chosen. Returns whether that worked. */
export async function saveSettings(settings: Settings): Promise<boolean> {
  if (current.value.state !== "open") return false;
  const { personId } = current.value;
  outdateLooks();
  try {
    const { error } = await api.PATCH("/api/v1/session/settings", {
      body: { personId, ...settings },
    });
    outdateLooks();
    if (error?.code === "session.other_person") void lookAgain();
    return !error;
  } catch {
    return false;
  }
}

/** Finds out who is signed in. Somebody who is not goes to the sign-in page. */
export async function openSession(): Promise<void> {
  current.value = { state: "unknown" };
  try {
    const { data, error } = await api.GET("/api/v1/session");
    if (data) open(data);
    else if (error.code === "session.missing") {
      rememberPage();
      // Not in the history: the back button would only lead here again.
      location.replace(signInPage());
    } else current.value = { state: "failed", reason: errorText(error) };
  } catch {
    current.value = {
      state: "failed",
      reason: t("connection.failed"),
    };
  }
}

/** Looks whether something changed in another tab. Without an answer everything stays as it is. */
export async function lookAgain(): Promise<void> {
  const before = current.value;
  try {
    const { data, error } = await api.GET("/api/v1/session");
    if (leaving.value) return;
    // In the meantime something newer was found out. That somebody else signed in is always news.
    if (current.value !== before && (!data || data.personId === person)) return;
    if (data) open(data);
    else if (error.code === "session.missing")
      current.value = { state: "ended" };
  } catch {
    // The page says that there is no connection.
  }
}

/**
 * Looks again when the person comes back to this tab. Never on a timer: every question counts as use, so an open tab
 * would keep the session alive.
 */
export function watchSession(): void {
  const look = () => {
    if (["open", "ended"].includes(current.value.state)) void lookAgain();
  };
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible") look();
  });
  // The browser brought back a page that it had kept.
  addEventListener("pageshow", ({ persisted }) => {
    if (!persisted) return;
    forgetPage(); // They turned back on the way to the sign-in.
    look();
  });
}

/**
 * Signs out. Returns whether the session of the sign-in engine has ended too, or undefined if there is nothing to say:
 * no connection, or a sign-out is already running or done.
 */
export async function signOut(): Promise<
  { everywhere: boolean } | { problem: string } | undefined
> {
  if (leaving.value || current.value.state !== "open") return undefined;
  leaving.value = true;
  try {
    const { data, error } = await api.DELETE("/api/v1/session");
    if (error && error.code !== "session.missing")
      return { problem: errorText(error) };
    forgetPage();
    forgetDraft();
    current.value = { state: "ended" };
    // Without data the session was over before, and nobody could tell the engine.
    return { everywhere: data?.everywhere ?? false };
  } catch {
    // The page says that there is no connection.
    return undefined;
  } finally {
    leaving.value = false;
  }
}
