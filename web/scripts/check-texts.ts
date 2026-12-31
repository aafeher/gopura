// Finds missing, unused and broken texts in locales/. The rules are in docs/i18n.md.
import { globSync, readdirSync, readFileSync } from "node:fs";

export interface Input {
  /** language → file → content */
  locales: Record<string, Record<string, unknown>>;
  /** The languages that the interface offers. */
  offered: string[];
  /** The error codes of the API. */
  codes: string[];
  /** The source of the interface. */
  source: string;
}

type Forms = Record<string, string>;
const categories = new Set(["zero", "one", "two", "few", "many", "other"]);

/** Returns the texts by key. A text that depends on a number has several forms. */
function flatten(value: unknown, path = ""): Map<string, string | Forms> {
  if (typeof value === "string") return new Map([[path, value]]);
  if (typeof value !== "object" || value === null || Array.isArray(value))
    return new Map([[path, ""]]);
  const names = Object.keys(value);
  if (names.includes("other") && names.every((name) => categories.has(name)))
    return new Map([[path, value as Forms]]);
  return new Map(
    Object.entries(value).flatMap(([name, inner]) => [
      ...flatten(inner, path ? `${path}.${name}` : name),
    ]),
  );
}

const forms = (text: string | Forms): Forms =>
  typeof text === "string" ? { other: text } : text;

const placeholders = (text: string): string[] =>
  [...new Set(text.match(/\{\w+\}/g))].sort();

function broken(text: unknown): string | undefined {
  if (typeof text !== "string" || !text.trim()) return "is empty";
  if (text !== text.trim()) return "starts or ends with a space";
  // They have a meaning in the translation library.
  if (/[|@]/.test(text)) return 'contains "|" or "@"';
  if (/[{}]/.test(text.replace(/\{[a-zA-Z]\w*\}/g, "")))
    return "contains a brace that is not part of a {name}";
  if (/<\/?\w/.test(text)) return "contains HTML";
  return undefined;
}

export function checkTexts(input: Input): string[] {
  const problems: string[] = [];
  const { en: english = {} } = input.locales;

  const languages = Object.keys(input.locales).sort();
  const offered = [...input.offered].sort();
  if (languages.join() !== offered.join())
    problems.push(
      `locales/ has ${languages.join(", ")}, but the interface offers ${offered.join(", ")}`,
    );

  for (const [language, files] of Object.entries(input.locales)) {
    const wanted = new Intl.PluralRules(language).resolvedOptions()
      .pluralCategories;
    for (const [file, content] of Object.entries(files)) {
      for (const [key, text] of flatten(content)) {
        const name = `${language}/${file}: ${key}`;
        for (const form of Object.values(forms(text))) {
          const problem = broken(form);
          if (problem) problems.push(`${name} ${problem}`);
        }
        if (typeof text === "string") continue;
        const has = Object.keys(text);
        for (const form of wanted.filter((form) => !has.includes(form)))
          problems.push(`${name} has no form "${form}"`);
        for (const form of has.filter(
          (form) => !wanted.includes(form as never),
        ))
          problems.push(`${name} has the form "${form}", which is never used`);
      }
    }
  }

  for (const [language, files] of Object.entries(input.locales)) {
    for (const file of new Set([
      ...Object.keys(english),
      ...Object.keys(files),
    ])) {
      const source = flatten(english[file] ?? {});
      const translated = flatten(files[file] ?? {});
      for (const [key, text] of source) {
        const translation = translated.get(key);
        const name = `${language}/${file}: ${key}`;
        if (translation === undefined) {
          problems.push(`${name} is missing`);
          continue;
        }
        if (typeof text !== typeof translation) {
          problems.push(`${name} depends on a number in one language only`);
          continue;
        }
        const wanted = placeholders(forms(text).other ?? "");
        for (const [form, content] of Object.entries(forms(translation))) {
          const found = placeholders(content);
          const where =
            typeof text === "string" ? "" : ` in the form "${form}"`;
          for (const extra of found.filter((one) => !wanted.includes(one)))
            problems.push(
              `${name} has the unknown placeholder ${extra}${where}`,
            );
          // "one" may say "a day" instead of "{count} day".
          for (const lost of wanted.filter((one) => !found.includes(one)))
            if (form === "other" || lost !== "{count}")
              problems.push(`${name} has no ${lost}${where}`);
        }
      }
      for (const key of translated.keys())
        if (!source.has(key))
          problems.push(
            `${language}/${file}: ${key} does not exist in English`,
          );
    }
  }

  const errors = flatten(english["errors.json"] ?? {});
  for (const code of input.codes)
    if (!errors.has(code)) problems.push(`en/errors.json: ${code} is missing`);
  for (const key of errors.keys())
    if (!input.codes.includes(key))
      problems.push(`en/errors.json: ${key} is not an error of the API`);

  for (const key of flatten(english["ui.json"] ?? {}).keys())
    if (
      !input.source.includes(`"${key}"`) &&
      !input.source.includes(`'${key}'`)
    )
      problems.push(`en/ui.json: ${key} is not used`);

  return problems;
}

/** Checks the texts of the sign-in pages: language → content of the file. */
export function checkSignInTexts(files: Record<string, string>): string[] {
  const problems: string[] = [];
  const texts = Object.fromEntries(
    Object.entries(files).map(([language, content]) => {
      const found = new Map<string, string>();
      for (const line of content.split("\n")) {
        if (!line.trim() || line.startsWith("#")) continue;
        const [, key = "", text = ""] = /^([\w.-]+)=(.*)$/.exec(line) ?? [];
        const name = `${language}: ${key}`;
        if (!key) problems.push(`${language}: "${line}" is not a text`);
        else if (found.has(key)) problems.push(`${name} is there twice`);
        else if (!text.trim()) problems.push(`${name} is empty`);
        // One quote alone disappears and switches the placeholders off.
        else if (/(?<!')'(?!')/.test(text))
          problems.push(`${name} has a single quote, write two`);
        if (/keycloak/i.test(text)) problems.push(`${name} names the engine`);
        found.set(key, text);
      }
      return [language, found];
    }),
  );
  const numbered = (text: string) =>
    [...new Set(text.match(/\{\d/g))].sort().join();
  for (const [language, translated] of Object.entries(texts))
    for (const [key, text] of texts["en"] ?? []) {
      const translation = translated.get(key);
      // The text of the engine would appear, in another tone.
      if (translation === undefined)
        problems.push(`${language}: ${key} is missing`);
      else if (numbered(translation) !== numbered(text))
        problems.push(`${language}: ${key} has other placeholders`);
    }
  return problems;
}

function read(): Input {
  const root = new URL("../../", import.meta.url);
  const text = (path: string) => readFileSync(new URL(path, root), "utf8");
  const list = (path: string) => readdirSync(new URL(path, root));
  const folders = (path: string) =>
    readdirSync(new URL(path, root), { withFileTypes: true })
      .filter((entry) => entry.isDirectory())
      .map(({ name }) => name);

  const parse = (path: string): unknown => {
    try {
      return JSON.parse(text(path));
    } catch (cause) {
      throw new Error(`${path} is not valid JSON`, { cause });
    }
  };

  const locales = Object.fromEntries(
    folders("locales").map((language) => [
      language,
      Object.fromEntries(
        // A folder can hold a glossary too.
        list(`locales/${language}`)
          .filter((file) => file.endsWith(".json"))
          .map((file) => [file, parse(`locales/${language}/${file}`)]),
      ),
    ]),
  );
  // Other types have a code too, so it must be the one of Problem.
  const enumeration =
    /^ +Problem: \{[^;]*? code: ((?:"[\w.]+"(?: \| )?)+);/m.exec(
      text("web/src/api/generated/schema.ts"),
    )?.[1];
  if (!enumeration) throw new Error("schema.ts lists no error codes");
  return {
    locales,
    offered: [
      ...text("web/src/i18n/index.ts").matchAll(/"\.\/languages\/([\w-]+)"/g),
    ].map(([, language]) => language ?? ""),
    codes: [...enumeration.matchAll(/"([\w.]+)"/g)].map(
      ([, code]) => code ?? "",
    ),
    source: globSync("web/src/**/*.{ts,vue}", { cwd: root })
      .filter((path) => !path.endsWith(".test.ts"))
      .map(text)
      .join("\n"),
  };
}

if (import.meta.main) {
  const input = read();
  const problems = [
    ...checkTexts(input),
    ...checkSignInTexts(
      Object.fromEntries(
        Object.keys(input.locales).map((language) => [
          language,
          readFileSync(
            new URL(
              `../../keycloak/theme/gopura/login/messages/messages_${language}.properties`,
              import.meta.url,
            ),
            "utf8",
          ),
        ]),
      ),
    ).map((problem) => `sign-in pages, ${problem}`),
  ];
  for (const problem of problems) console.error(problem);
  if (problems.length > 0) process.exitCode = 1;
}
