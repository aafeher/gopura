import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { lightColors, signInMails, type Mail } from "../scripts/sign-in-mail";

const tokens = readFileSync(
  new URL("../src/styles/tokens.css", import.meta.url),
  "utf8",
);
const mail: Mail = {
  subject: "Subject",
  text: "Text",
  button: "Button",
  expiry: "Ends in {duration}",
  note: "Note",
};
const all = {
  passwordReset: mail,
  emailVerification: mail,
  executeActions: { ...mail, text: "Do {actions}" },
};
const line = (texts: Record<string, Mail>, key: string) =>
  signInMails(texts, tokens).find((text) => text.startsWith(`${key}=`));

describe("the e-mails of the sign-in engine", () => {
  it("refuses a mail that the engine does not send, and a missing one", () => {
    expect(() => signInMails({ ...all, other: mail }, tokens)).toThrow("other");
    const { passwordReset, emailVerification } = all;
    expect(() =>
      signInMails({ passwordReset, emailVerification }, tokens),
    ).toThrow("executeActions");
  });

  it("refuses a value that the engine does not have for this mail", () => {
    const wrong = { ...mail, note: "Do {actions}" };
    expect(() => signInMails({ ...all, passwordReset: wrong }, tokens)).toThrow(
      "actions",
    );
  });

  it("refuses a color that is missing", () => {
    expect(() => signInMails(all, ".light { }")).toThrow("canvas");
  });

  it("gives every value the number of the engine", () => {
    expect(line(all, "passwordResetBody")).toContain("Ends in {3}");
    expect(line(all, "executeActionsBody")).toContain("Do {3}");
    expect(line(all, "executeActionsBody")).toContain("Ends in {4}");
  });

  it("keeps characters that mean something to the engine or to HTML", () => {
    const special = {
      ...all,
      passwordReset: { ...mail, text: "It's <b> & c" },
    };
    expect(line(special, "passwordResetBody")).toContain("It''s <b> & c");
    expect(line(special, "passwordResetBodyHtml")).toContain(
      "It''s &lt;b&gt; &amp; c",
    );
  });

  it("uses the light colors", () => {
    expect(line(all, "passwordResetBodyHtml")).toContain(
      lightColors(tokens)["accent"],
    );
  });
});
