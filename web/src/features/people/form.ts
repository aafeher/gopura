import { useToast } from "@nuxt/ui/composables/useToast";
import { nextTick, onBeforeUnmount, type Ref } from "vue";

import { RequestFailed } from "../../api/client";
import type { Problem } from "../../api/client";
import { failureText, t } from "../../i18n";

export type Field =
  "givenName" | "familyName" | "username" | "email" | "managerId";

/** The fields that only one kind of failure is about. */
const fieldOf: Partial<Record<Problem["code"], Field>> = {
  "person.username_taken": "username",
  "person.email_taken": "email",
  "person.manager_circle": "managerId",
};

/** What is wrong with each field. The API knows the rules, here is what to do about each of them. */
export function mistakesOf(error: unknown): Partial<Record<Field, string>> {
  if (!(error instanceof RequestFailed)) return {};
  const { problem } = error;
  const field = fieldOf[problem.code];
  if (field) return { [field]: failureText(error) };
  const texts: Record<Field, string> = {
    givenName: t("people.invite.nameInvalid"),
    familyName: t("people.invite.nameInvalid"),
    username: t("people.invite.usernameInvalid"),
    email: t("people.invite.emailInvalid"),
    managerId: t("people.manager.invalid"),
  };
  return Object.fromEntries(
    (Object.keys(texts) as Field[])
      .filter((name) =>
        problem.errors?.some(({ location }) => location === `body.${name}`),
      )
      .map((name) => [name, texts[name]]),
  );
}

/**
 * Runs what a form sends. It can take a while, and nobody has to wait here: "done" runs only if the form is still there,
 * and otherwise a message says that it failed. In the form the first field with a mistake gets the focus.
 */
export function useSubmission(form: Ref<HTMLFormElement | undefined>) {
  const toast = useToast();
  let left = false;
  onBeforeUnmount(() => {
    left = true;
  });
  return async function <T>(
    send: () => Promise<T>,
    done: (result: T) => unknown,
    failed: () => string,
  ): Promise<void> {
    try {
      const result = await send();
      if (!left) await done(result);
    } catch (failure) {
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
      form.value?.querySelector<HTMLElement>("[aria-invalid=true]")?.focus();
    }
  };
}
