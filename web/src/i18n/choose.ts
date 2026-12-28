/**
 * Returns the first wish that is available, also without its region: "hu-HU" finds "hu". English is the last resort.
 */
export function chooseLanguage<Tag extends string>(
  wishes: readonly (string | null | undefined)[],
  available: readonly Tag[],
): Tag | "en" {
  for (const wish of wishes) {
    let locale: Intl.Locale;
    try {
      locale = new Intl.Locale(wish ?? "");
    } catch {
      continue; // Not a language tag. Stored values can be anything.
    }
    const found =
      available.find((tag) => tag === locale.baseName) ??
      available.find((tag) => tag === locale.language);
    if (found) return found;
  }
  return "en";
}
