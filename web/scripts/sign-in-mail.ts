// Prints the texts of the e-mails that the sign-in engine sends, for one language. Its templates are not copied, so the
// look is part of each text. scripts/generate-theme.sh uses it.
import { readFileSync } from "node:fs";

export interface Mail {
  subject: string;
  text: string;
  button: string;
  expiry: string;
  note: string;
}

/** The mails, and the number that the engine gives to each value. */
const mails: Record<string, Record<string, number>> = {
  passwordReset: { link: 0, duration: 3 },
  emailVerification: { link: 0, duration: 3 },
  executeActions: { link: 0, actions: 3, duration: 4 },
};

/** Reads the light colors. Mail programs know no variables, and most of them darken a message by themselves. */
export function lightColors(tokens: string): Record<string, string> {
  const block = /\.light \{([^}]*)\}/.exec(tokens)?.[1] ?? "";
  return Object.fromEntries(
    [...block.matchAll(/--([\w-]+): (#[0-9a-f]{6});/g)].map(
      ([, name = "", value = ""]) => [name, value],
    ),
  );
}

export function signInMails(
  texts: Record<string, Mail>,
  tokens: string,
): string[] {
  const colors = lightColors(tokens);
  const color = (name: string) => {
    const value = colors[name];
    if (!value) throw new Error(`There is no color "${name}".`);
    return value;
  };
  const unknown = Object.keys(texts).filter((name) => !(name in mails));
  if (unknown.length > 0)
    throw new Error(`The sign-in engine sends no mail "${unknown.join()}".`);

  const font = "font-family:Inter,Segoe UI,Helvetica,Arial,sans-serif";
  const paragraph = (text: string, ...styles: string[]) =>
    `<p style="${["margin:0 0 16px", "line-height:1.5", ...styles].join(";")}">${text}</p>`;

  return Object.entries(mails).flatMap(([name, numbers]) => {
    const mail = texts[name];
    if (!mail) throw new Error(`The mail "${name}" has no texts.`);
    const say = (text: string) =>
      text.replaceAll("'", "''").replace(/\{(\w+)\}/g, (_, value: string) => {
        const number = numbers[value];
        if (number === undefined)
          throw new Error(`The mail "${name}" has no value "${value}".`);
        return `{${String(number)}}`;
      });
    const html = (text: string) =>
      say(text)
        .replaceAll("&", "&amp;")
        .replaceAll("<", "&lt;")
        .replaceAll(">", "&gt;");
    const link = say("{link}");
    // The engine removes "display". So the height of the line keeps the button away from the text around it.
    const page = [
      `<div style="background-color:${color("canvas")};padding:32px 16px;${font}">`,
      `<div style="max-width:480px;margin:0 auto;padding:32px;background-color:${color("surface")};border:1px solid ${color("line")};border-radius:8px;color:${color("fg")};font-size:16px">`,
      paragraph("Gopura", "font-weight:600", `color:${color("accent")}`),
      `<h1 style="margin:0 0 16px;font-size:20px;line-height:1.3">${html(mail.subject)}</h1>`,
      paragraph(html(mail.text)),
      `<p style="margin:0 0 16px;line-height:3"><a href="${link}" style="padding:12px 20px;border-radius:6px;background-color:${color("accent")};color:${color("on-accent")};font-weight:600;text-decoration:none">${html(mail.button)}</a></p>`,
      paragraph(html(mail.expiry), "font-size:14px", `color:${color("muted")}`),
      `<p style="margin:0;line-height:1.5;font-size:14px;color:${color("muted")}">${html(mail.note)}</p>`,
      "</div></div>",
    ].join("");
    const plain = [mail.text, "{link}", mail.expiry, mail.note]
      .map(say)
      .join("\\n\\n");
    return [
      `${name}Subject=${say(mail.subject)}`,
      `${name}Body=${plain}`,
      `${name}BodyHtml=${page}`,
    ];
  });
}

if (import.meta.main) {
  const language = process.argv[2] ?? "";
  const read = (path: string) =>
    readFileSync(new URL(`../../${path}`, import.meta.url), "utf8");
  const pages = read(
    `keycloak/theme/gopura/login/messages/messages_${language}.properties`,
  );
  console.log(
    [
      `# Written by "mise run gen" from locales/${language}/sign-in-mail.json. Do not edit.`,
      ...signInMails(
        JSON.parse(read(`locales/${language}/sign-in-mail.json`)) as Record<
          string,
          Mail
        >,
        read("web/src/styles/tokens.css"),
      ),
      // A mail names the tasks like the pages do.
      ...pages.split("\n").filter((line) => line.startsWith("requiredAction.")),
    ].join("\n"),
  );
}
