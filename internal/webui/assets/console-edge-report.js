// console-edge-report.js - the EDGE tab's REPORT (features/edge/report.feature section 10): is this
// Edge healthy, what changed, and what needs a look. It is `roger edge report` in the browser. This
// script decides NOTHING: the server sends the report from internal/edgereport, every figure and
// every word of it, and the windows on offer. This only lays the sections out, and it only ever
// writes TEXT: a name a device chose can never become an element.
(function (root) {
  "use strict";

  function el(doc, tag, cls, s) {
    var e = doc.createElement(tag);
    if (cls) e.className = cls;
    if (s != null) e.textContent = s;
    return e;
  }

  // reset empties host and shows or hides it.
  function reset(host, shown) {
    if (host.replaceChildren) host.replaceChildren();
    host.hidden = !shown;
  }

  // head is the title and one button per window; the window in force is pressed.
  function head(doc, d, opts) {
    var h = el(doc, "div", "report-head mono");
    h.appendChild(el(doc, "b", "", "REPORT"));
    var now = d && d.report ? d.report.window : "";
    ((d && d.windows) || []).forEach(function (w) {
      var b = el(doc, "button", "report-window" + (w === now ? " report-window-on" : ""), w);
      b.type = "button";
      b.setAttribute("aria-pressed", w === now ? "true" : "false");
      b.addEventListener("click", function () { if (opts.pick) opts.pick(w); });
      h.appendChild(b);
    });
    return h;
  }

  // render draws d = { windows, report } into host. opts: { pick(window) }.
  function render(doc, host, d, opts) {
    opts = opts || {};
    var r = d && d.report;
    reset(host, !!(r && r.sections));
    if (host.hidden) return;
    host.appendChild(head(doc, d, opts));
    var grid = el(doc, "div", "report-grid");
    r.sections.forEach(function (s) {
      var box = el(doc, "section", "report-section");
      box.appendChild(el(doc, "h3", "report-title mono", s.title));
      (s.lines || []).forEach(function (l) {
        box.appendChild(el(doc, "div", "report-line mono" + (l.alarm ? " report-alarm" : ""), l.text));
      });
      grid.appendChild(box);
    });
    host.appendChild(grid);
  }

  // fail says the report could not be read, in the server's words: never an empty report.
  function fail(doc, host, message) {
    reset(host, true);
    host.appendChild(head(doc, null, {}));
    host.appendChild(el(doc, "div", "report-error mono", message));
  }

  var api = { render: render, fail: fail };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleEdgeReport = api;
  }
})(this);
