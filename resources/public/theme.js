// Runs before first paint (not deferred): ?theme=dark|light (a link or a headless screenshot),
// else the saved theme, else the system preference, as data-theme on <html> (the UI8Kit theme
// reads data-theme="dark" or the .dark class). ui.js keeps the toggle's aria-pressed in sync.
(function () {
  var t = null;
  try { t = new URLSearchParams(window.location.search).get("theme"); } catch (_) {}
  if (t !== "dark" && t !== "light") {
    try { t = localStorage.getItem("theme"); } catch (_) {}
  }
  if (t !== "dark" && t !== "light") t = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  document.documentElement.setAttribute("data-theme", t);
  if (t === "dark") document.documentElement.classList.add("dark");
})();
