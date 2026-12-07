// Applies the saved theme before the first paint to avoid a flash of the wrong
// theme. Kept in sync with src/lib/preferences.ts.
(function () {
  try {
    var p = JSON.parse(localStorage.getItem("caravan.preferences") || "{}");
    var t = p.theme || "system";
    var dark = t === "dark" || t === "midnight" || (t === "system" && matchMedia("(prefers-color-scheme: dark)").matches);
    var r = document.documentElement;
    if (dark) r.classList.add("dark");
    if (t === "midnight") r.dataset.theme = "midnight";
    r.dataset.accent = p.accent || "indigo";
    r.dataset.density = p.density || "comfortable";
  } catch (e) {}
})();
