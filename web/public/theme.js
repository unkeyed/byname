// Runs before the app's CSS paints, so a dark theme never flashes light.
// A file rather than an inline script, because the CSP forbids inline scripts.
(function () {
  var t;
  try {
    t = localStorage.getItem("byname-theme");
  } catch (e) {}
  var dark = t === "dark" || (t !== "light" && matchMedia("(prefers-color-scheme: dark)").matches);
  if (dark) document.documentElement.classList.add("dark");
})();

// Downloads the reporting app's code alongside the entry script, which would
// otherwise ask for it only once it runs. Only in an entity, so signing in
// never downloads it.
(function () {
  var pages = document.currentScript.dataset.pages;
  if (!pages || !/^\/e\/[^/]/.test(location.pathname)) return;
  pages.split(" ").forEach(function (href) {
    var link = document.createElement("link");
    link.rel = "modulepreload";
    link.crossOrigin = "";
    link.href = href;
    document.head.append(link);
  });
})();
