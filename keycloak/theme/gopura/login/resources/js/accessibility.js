// The pages of the engine leave out some things that people need who use a keyboard or a screen reader. The pages are not
// ours to change, so this adds them afterwards.
addEventListener("DOMContentLoaded", () => {
  "use strict";
  // A field without a name, although a label stands above it: the label names a field that does not exist.
  for (const field of document.querySelectorAll(
    "input:not([type=hidden], [type=submit], [aria-label])",
  )) {
    const label = field.closest(".pf-v5-c-form__group")?.querySelector("label");
    if (field.labels.length === 0 && label && !label.control)
      label.htmlFor = field.id;
  }
  // Headings below the title of the page that skip a level.
  for (const heading of document.querySelectorAll("main :is(h3, h4)"))
    heading.setAttribute("aria-level", "2");
  // English words that the engine reads out in every language. The message itself says what it is about.
  const message = document.querySelector('[aria-label="Warning alert"]');
  message?.removeAttribute("aria-label");
  message?.querySelector(".pf-screen-reader")?.remove();
  // A fixed order that jumps over the rest of the page.
  for (const element of document.querySelectorAll("[tabindex]"))
    if (element.tabIndex > 0) element.removeAttribute("tabindex");

  // The devices of somebody who has more than one authenticator app. Nothing shows which one counts at first.
  const devices = document.querySelectorAll("[id^=kc-otp-credential-]");
  const chosen = document.getElementById("selectedCredentialId");
  const show = () => {
    for (const device of devices) {
      const counts = device.getAttribute("onclick").includes(chosen.value);
      device.classList.toggle("pf-m-selected", counts);
      device.setAttribute("aria-pressed", String(counts));
    }
  };
  for (const device of devices) {
    device.setAttribute("role", "button");
    device.tabIndex = 0;
    device.addEventListener("click", show);
  }
  show();
  // Buttons that only answer to a mouse.
  for (const button of document.querySelectorAll("div[role=button]"))
    button.addEventListener("keydown", (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      button.click();
    });
});
