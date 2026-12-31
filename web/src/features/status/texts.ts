import { hasText, t, type TextKey } from "../../i18n";
import type { Check } from "./queries";

/** What helps, if anything has to be done. */
export function fixOf(code: Check["code"]): string | undefined {
  const key = `health.${code}.fix`;
  return hasText(key) ? t(key satisfies TextKey) : undefined;
}
