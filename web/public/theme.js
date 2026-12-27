// Sets the theme before the first paint. A file of its own, because the content security policy forbids inline scripts.
(function () {
  "use strict";
  const systemIsDark = matchMedia("(prefers-color-scheme: dark)");

  function remembered() {
    try {
      return localStorage.getItem("theme");
    } catch {
      // The browser forbids storage. The system decides.
      return null;
    }
  }
  let theme = remembered();

  function apply() {
    const dark =
      theme === "dark" || (theme !== "light" && systemIsDark.matches);
    document.documentElement.classList.toggle("dark", dark);
    document.documentElement.classList.toggle("light", !dark);
  }

  apply();
  systemIsDark.addEventListener("change", apply);
  // src/preferences.ts sends this when the person chooses.
  addEventListener("gopura:theme", (event) => {
    theme = event.detail;
    apply();
  });
  // Another tab changed the setting.
  addEventListener("storage", ({ key }) => {
    if (key !== "theme" && key !== null) return;
    theme = remembered();
    apply();
  });
})();
