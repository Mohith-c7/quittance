// Sets the theme before the first paint. index.html loads this file in its head, ahead of everything else, as a plain
// script, because the Content-Security-Policy allows no inline one. src/theme.ts does the same for every change
// after that; a test compares the two.
(function () {
  var choice = null;
  try {
    choice = localStorage.getItem("quittance-theme");
  } catch {
    // Storage can be blocked. The theme then follows the system.
  }
  if (choice !== "light" && choice !== "dark") {
    choice = matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  document.documentElement.dataset.theme = choice;
})();
