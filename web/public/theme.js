// Sets the theme before the first paint. A file of its own, because the content security policy forbids inline scripts.
(function () {
  "use strict";
  const systemIsDark = matchMedia("(prefers-color-scheme: dark)");

  function apply() {
    let theme = null;
    try {
      theme = localStorage.getItem("theme");
    } catch {
      // The browser forbids storage. The system decides.
    }
    const dark =
      theme === "dark" || (theme !== "light" && systemIsDark.matches);
    document.documentElement.classList.toggle("dark", dark);
    document.documentElement.classList.toggle("light", !dark);
  }

  apply();
  systemIsDark.addEventListener("change", apply);
  // Another tab changed the setting.
  addEventListener("storage", apply);
})();
