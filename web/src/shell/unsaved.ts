import { onScopeDispose, readonly, ref } from "vue";

import { session } from "../session";

/** The forms on this page. Each tells whether something would be lost now. */
const forms = new Set<() => boolean>();
const open = ref(false);
let question: Promise<boolean> | undefined;
let resolve: ((leave: boolean) => void) | undefined;

/** True while the person is asked. */
export const asking = readonly(open);

// Without a session the form is gone already, and nothing may stay of whoever used it.
const unsaved = () =>
  session.value.state === "open" && [...forms].some((loses) => loses());

/** Whether the page may be left. Asks if something would be lost. */
export function mayLeave(): true | Promise<boolean> {
  if (question) return question;
  if (!unsaved()) return true;
  open.value = true;
  position = positionNow();
  return (question = new Promise((answer) => (resolve = answer)));
}

/** What has been asked and not answered yet. */
export const pendingQuestion = (): Promise<boolean> | undefined => question;

// The back button works while the question is open, and the router would count every step as a wish of its own. So it does
// not hear of them, and they are taken back. This listener has to be older than that of the router.
let position = 0;
const positionNow = () =>
  (history.state as { position?: number } | null)?.position ?? 0;
addEventListener("popstate", (event) => {
  if (!question) return;
  event.stopImmediatePropagation();
  const steps = position - positionNow();
  if (steps !== 0) history.go(steps);
});

/** Closes the question. The answer counts when the dialog has given the focus back. */
export function closeQuestion(): void {
  open.value = false;
}
export function answerQuestion(leave: boolean): void {
  // The page is being loaded again for somebody else. An answer would make the router take back a step in the history, and
  // that can cancel the loading.
  if (session.value.state === "unknown") return;
  open.value = false;
  question = undefined;
  resolve?.(leave);
}

// The browser asks in its own words before it closes or reloads the page.
function beforeUnload(event: BeforeUnloadEvent): void {
  if (unsaved()) event.preventDefault();
}

/** Asks before the form is left, for as long as "loses" says that something would be lost. */
export function useUnsaved(loses: () => boolean): void {
  if (forms.size === 0) addEventListener("beforeunload", beforeUnload);
  forms.add(loses);
  onScopeDispose(() => {
    forms.delete(loses);
    if (forms.size === 0) removeEventListener("beforeunload", beforeUnload);
  });
}

/** Whether a form would send something else than it did at the beginning. */
export function useChanges(body: () => unknown) {
  const now = () => JSON.stringify(body());
  let first = now();
  return {
    changed: () => now() !== first,
    /** This is the beginning. */
    begin: () => {
      first = now();
    },
  };
}
