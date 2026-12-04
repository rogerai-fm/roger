// console-fold.js - the owner closes the sections they do not need (features/console/fold.feature).
// A heading marked data-fold="name" closes the body with id "fold-name". The closed list is a
// convenience kept in this browser, nowhere else. A browser that will not keep it (a private
// window, blocked storage) still folds: the list just does not outlive the page. A closed body
// is only hidden: the page keeps filling it.
(function (root) {
  "use strict";

  var KEY = "roger.console.folded";

  // The browser's storage can refuse to be read, written or even named, so every use is guarded.
  function read(env) {
    try { return String(env.store().getItem(KEY) || ""); } catch (e) { return ""; }
  }
  function write(env, names) {
    try { env.store().setItem(KEY, names.join(" ")); } catch (e) { /* not kept: still folded */ }
  }

  // seen says whether the owner can see a section's heading: nothing around it is hidden. The
  // tab's own panel does not count, so the answer holds while another tab is up.
  function seen(part) {
    for (var n = part.head.parentNode; n && n.getAttribute && n.getAttribute("role") !== "tabpanel"; n = n.parentNode) {
      if (n.hidden) return false;
    }
    return true;
  }

  // mount wires every section on the page. env: { store() -> Storage, all, watch(again) }.
  // env.all, when given, is the one button that closes or opens them all. It speaks for the
  // sections on show, so env.watch, when given, is told what to call when the page shows or
  // hides one.
  function mount(doc, env) {
    var parts = [], all = env.all || null, kept = read(env).split(" ");
    Array.prototype.forEach.call(doc.querySelectorAll("[data-fold]"), function (head) {
      var name = head.getAttribute("data-fold"), body = doc.getElementById("fold-" + name);
      if (!body) return;
      var btn = doc.createElement("button");
      btn.setAttribute("type", "button");
      btn.className = "fold-btn";
      btn.textContent = head.textContent;
      btn.setAttribute("aria-controls", "fold-" + name);
      head.textContent = "";
      head.appendChild(btn);
      var part = { name: name, head: head, body: body, btn: btn };
      parts.push(part);
      set(part, kept.indexOf(name) >= 0);
      btn.addEventListener("click", function () { set(part, !body.hidden); keep(); });
    });

    function set(part, closed) {
      part.body.hidden = closed;
      part.btn.setAttribute("aria-expanded", closed ? "false" : "true");
    }
    // closed is the list as the page shows it now. Only sections the page has are on it, so a
    // name kept from an older page drops out at the next press.
    function closed() {
      return parts.filter(function (p) { return p.body.hidden; }).map(function (p) { return p.name; });
    }
    // open says whether any section on show is open: then the control closes, else it opens.
    function open() {
      return parts.some(function (p) { return seen(p) && !p.body.hidden; });
    }
    function label() {
      if (!all) return;
      all.hidden = !parts.some(seen);
      all.textContent = open() ? "collapse all" : "expand all";
    }
    function keep() {
      label();
      write(env, closed());
    }

    label();
    if (all) {
      all.addEventListener("click", function () {
        var close = open();
        parts.forEach(function (p) { set(p, close); });
        keep();
      });
    }
    if (env.watch) env.watch(label);
  }

  var api = { mount: mount };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleFold = api;
  }
})(this);
