// console-theme.js - the header's THEME control (features/console/theme.feature): auto, light,
// dark and round again. The server writes the saved choice onto the page as it serves it
// (data-theme on the root), so this only shows that choice, changes it at once on a press, and
// hands the new one to the page to save. A choice that could not be saved goes back.
(function (root) {
  "use strict";

  var ORDER = ["auto", "light", "dark"];

  // current is the choice the page is marked with. No mark, or one that is not a theme, is auto.
  function current(page) {
    var at = ORDER.indexOf(page.getAttribute("data-theme"));
    return at > 0 ? ORDER[at] : ORDER[0];
  }

  function apply(page, btn, theme) {
    if (theme === ORDER[0]) {
      if (ORDER.indexOf(page.getAttribute("data-theme")) > 0) page.removeAttribute("data-theme");
    } else {
      page.setAttribute("data-theme", theme);
    }
    btn.textContent = "theme " + theme;
    btn.setAttribute("aria-label", "theme: " + theme + ". press to change");
  }

  // mount wires the button. env: { save(theme) -> Promise, error(e) }.
  function mount(doc, btn, env) {
    if (!btn) return;
    var page = doc.documentElement;
    apply(page, btn, current(page));
    // One save at a time: a press while one is on its way does nothing, so two saves cannot
    // cross and leave the page and the config apart.
    var saving = false;
    btn.addEventListener("click", function () {
      if (saving) return;
      saving = true;
      var was = current(page), next = ORDER[(ORDER.indexOf(was) + 1) % ORDER.length];
      apply(page, btn, next);
      env.save(next).then(function () { saving = false; }, function (e) {
        saving = false;
        apply(page, btn, was);
        env.error(e);
      });
    });
  }

  var api = { mount: mount };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleTheme = api;
  }
})(this);
