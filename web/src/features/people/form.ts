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
