// console-edge-scene.js - the EDGE tab's SCENE (features/edge/board.feature section 17): every
// device as the sprite of its kind, in its state, on a wire from this machine's mast. It is the
// terminal's [3] EDGE scene in the browser. This script decides NOTHING about a state or a sprite:
// the server sends d.scene from internal/edgescene (the art, the shape, the words), and this only
// lays it out. A state or a kind added there reaches both surfaces; a test fails if the stylesheet
// has no class for it.
(function (root) {
  "use strict";

  function el(doc, tag, cls, s) {
    var e = doc.createElement(tag);
    if (cls) e.className = cls;
    if (s != null) e.textContent = s;
    return e;
  }

  // still reports whether the viewer asked for reduced motion.
  function still(win) {
    try { return !!(win && win.matchMedia && win.matchMedia("(prefers-reduced-motion: reduce)").matches); } catch (e) { return true; }
  }

  // render draws d.scene into host. opts: { big, selected, select(id), win }. It returns a stop()
  // that ends the mast's ringing, or null when there is no scene to draw.
  function render(doc, host, d, opts) {
    opts = opts || {};
    var scene = d && d.scene;
    if (host.replaceChildren) host.replaceChildren();
    if (!scene || !scene.devices || !scene.devices.length) { host.hidden = true; return null; }
    host.hidden = false;

    var head = el(doc, "div", "scene-head mono");
    head.appendChild(el(doc, "b", "", "YOUR EDGE"));
    head.appendChild(el(doc, "span", "scene-total", " " + scene.total + (scene.total === 1 ? " device" : " devices")));
    var bar = el(doc, "div", "scene-bar");
    (scene.legend || []).forEach(function (l) {
      var n = (scene.counts || {})[l.state] || 0;
      if (!n) return;
      head.appendChild(el(doc, "span", "scene-count scene-state-" + l.state, " " + l.cell + n));
      if (l.state !== "near") {
        var seg = el(doc, "span", "scene-seg scene-state-" + l.state);
        seg.style.flexGrow = String(n);
        seg.title = n + " " + l.word;
        bar.appendChild(seg);
      }
    });
    host.appendChild(head);
    host.appendChild(bar);

    var grid = el(doc, "div", "scene-grid" + (opts.big ? " scene-big" : ""));
    var mast = null, rings = null;
    scene.devices.forEach(function (dev) {
      var tile = el(doc, dev.id ? "button" : "div", "scene-tile scene-state-" + dev.state + " scene-kind-" + dev.kind + " scene-wire-" + dev.wire +
        (dev.id && dev.id === opts.selected ? " scene-selected" : ""));
      if (dev.id) {
        tile.type = "button";
        tile.setAttribute("data-id", dev.id);
        tile.addEventListener("click", function () { if (opts.select) opts.select(dev.id); });
      }
      var art = el(doc, "pre", "scene-art", (opts.big ? dev.big : dev.art).join("\n"));
      art.setAttribute("aria-hidden", "true");
      tile.appendChild(art);
      tile.appendChild(el(doc, "b", "scene-name", dev.name));
      tile.appendChild(el(doc, "span", "scene-word", dev.word));
      tile.appendChild(el(doc, "span", "scene-does", dev.does));
      grid.appendChild(tile);
      if (dev.hub) { mast = { art: art, rows: (opts.big ? dev.big : dev.art).slice() }; rings = opts.big ? dev.big_rings : dev.rings; }
    });
    host.appendChild(grid);

    var legend = el(doc, "div", "scene-legend mono");
    (scene.legend || []).forEach(function (l) {
      legend.appendChild(el(doc, "span", "scene-state-" + l.state, l.cell + " " + l.word));
    });
    host.appendChild(legend);

    // The mast rings, unless the viewer asked for stillness. The frames are the server's.
    if (!mast || !rings || rings.length < 2 || still(opts.win)) return function () {};
    var f = 0;
    var timer = (opts.win || root).setInterval(function () {
      f = (f + 1) % rings.length;
      mast.rows[0] = rings[f];
      mast.art.textContent = mast.rows.join("\n");
    }, 640);
    return function () { (opts.win || root).clearInterval(timer); };
  }

  var api = { render: render };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleEdgeScene = api;
  }
})(this);
