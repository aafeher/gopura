import { useToast } from "@nuxt/ui/composables/useToast";
import { nextTick, onBeforeUnmount, type Ref } from "vue";

import { failureText } from "../i18n";
import { useUnsaved } from "./unsaved";

/** The first field with a mistake gets the focus. */
export function focusMistake(form: HTMLElement | undefined): void {
  form?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus();
}

/**
 * Runs what a form sends. It can take a while, and nobody has to wait here: "done" runs only if the form is still there,
 * and otherwise a message says that it failed. In the form the first field with a mistake gets the focus. Whoever leaves
 * the form before that is asked first if it has changed.
 */
export function useSubmission(
  form: Readonly<Ref<HTMLElement | undefined>>,
  changed: () => boolean,
) {
  const toast = useToast();
  let left = false;
  /** It is under way, or it has arrived. */
  let sent = false;
  useUnsaved(() => !sent && changed());
  onBeforeUnmount(() => {
    left = true;
  });
  return async function <T>(
    send: () => Promise<T>,
    done: (result: T) => unknown,
    failed: () => string,
  ): Promise<void> {
    sent = true;
    try {
      const result = await send();
      if (!left) await done(result);
    } catch (failure) {
      sent = false;
      if (left) {
        toast.add({
          title: failed(),
          description: failureText(failure),
          color: "error",
          duration: 0, // Until it is closed: nothing else says it.
          icon: "i-lucide-circle-alert",
        });
        return;
      }
      await nextTick();
      focusMistake(form.value);
    }
  };
}
