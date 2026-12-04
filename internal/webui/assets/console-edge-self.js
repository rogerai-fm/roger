// console-edge-self.js - this machine's rename and allow controls on the EDGE tab: the terminal's
// n (rename this roger) and y (the line that allows another machine), features/edge/
// console_parity.feature section 6. The page's poll redraws the controls every second; keep()
// tells it when to leave them alone, so a name being typed is never wiped.
(function (root) {
  "use strict";

  function el(doc, tag, cls, text) {
    var e = doc.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  function button(doc, cls, text) {
    var b = el(doc, "button", cls, text);
    b.setAttribute("type", "button");
    return b;
  }

  // create holds what the owner opened. env: { post(path, body) -> Promise of the fresh Edge,
  // redraw(d), toast(words), error(e), copy(text, btn), later(fn) }.
  function create(env) {
    var open = "", sending = false, focusBox = false;
    var later = env.later || function (f) { setTimeout(f, 0); };

    // keep says the page must not redraw the bar: a rename is open, wherever the focus went.
    function keep(bar, d) {
      return open === "rename" && !!d.rename_self && !!bar.querySelector("input.edge-rename-input");
    }

    function rename(doc, bar, d) {
      if (open !== "rename") {
        var start = button(doc, "btn small ghost", "rename " + (d.self_instance || "this roger"));
        start.addEventListener("click", function () { open = "rename"; focusBox = true; env.redraw(d); });
        bar.appendChild(start);
        return;
      }
      var input = el(doc, "input", "edge-rename-input");
      input.type = "text";
      input.value = d.self_instance || "";
      input.setAttribute("aria-label", "this roger's new name");
      var save = button(doc, "btn small", "save"), cancel = button(doc, "btn small ghost", "cancel");
      var close = function () { open = ""; input.blur(); env.redraw(d); };
      var commit = function () {
        var name = (input.value || "").trim();
        if (!name || name === d.self_instance) { close(); return; }
        if (sending) return; // a double Enter sends once
        sending = true;
        env.post("/api/edge/self/name", { name: name }).then(function (d2) {
          sending = false;
          open = "";
          env.toast("this roger is now " + name);
          input.blur();
          env.redraw(d2);
        }).catch(function (e) { sending = false; env.error(e); }); // a refusal, or a redraw that broke
      };
      save.addEventListener("click", commit);
      cancel.addEventListener("click", close);
      input.addEventListener("keydown", function (e) {
        if (e.key === "Enter") { e.preventDefault(); commit(); }
        else if (e.key === "Escape") { e.preventDefault(); close(); }
      });
      bar.appendChild(input); bar.appendChild(save); bar.appendChild(cancel);
      if (focusBox) { // only when it opens: a poll never pulls the focus back
        focusBox = false;
        later(function () { input.focus(); input.select(); });
      }
    }

    function allow(doc, bar, d) {
      var shown = open === "allow";
      var toggle = button(doc, "btn small ghost", shown ? "hide allow line" : "allow a machine");
      toggle.setAttribute("aria-expanded", shown ? "true" : "false");
      toggle.setAttribute("data-act", "allow");
      toggle.addEventListener("click", function () {
        open = shown ? "" : "allow";
        env.redraw(d);
        var again = bar.querySelector('[data-act="allow"]');
        if (again) again.focus(); // the keyboard keeps its place on the redrawn button
      });
      bar.appendChild(toggle);
      if (!shown) return;
      var line = el(doc, "div", "edge-allow-line"); // its own row, under the controls (console.css)
      line.appendChild(el(doc, "span", "muted small", "run this on the authority that should allow you: "));
      line.appendChild(el(doc, "code", null, d.allow_line));
      var copy = button(doc, "btn small ghost", "copy");
      copy.addEventListener("click", function () { env.copy(d.allow_line, copy); });
      line.appendChild(copy);
      bar.appendChild(line);
    }

    // draw adds the controls this build offers to the bar.
    function draw(doc, bar, d) {
      if (d.rename_self) rename(doc, bar, d);
      if (d.allow_line) allow(doc, bar, d);
    }

    return { keep: keep, draw: draw };
  }

  var api = { create: create };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleEdgeSelf = api;
  }
})(this);
