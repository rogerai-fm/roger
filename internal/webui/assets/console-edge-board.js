// console-edge-board.js - the EDGE tab's BOARD (features/edge/console_board.feature): a large Edge
// as the terminal's [3] EDGE draws it. One cell per device, chips and cards for what needs the
// owner, with the terminal's filter, sorts, groupings, sizes, tints and numbers-only view.
// This script decides NOTHING: GET /api/edge/board arranges the Edge with internal/edgeboard, the
// rules the terminal uses, and sends every word, every count, every shape and every choice on
// offer. This only lays that out and reports what the owner picked. Names are drawn as text.
(function (root) {
  "use strict";

  function el(doc, tag, cls, s) {
    var e = doc.createElement(tag);
    if (cls) e.className = cls;
    if (s != null) e.textContent = s;
    return e;
  }

  function clear(node) {
    node.replaceChildren();
  }

  // pick builds a labelled list of choices. It is filled from the server's own list.
  function pick(doc, bar, label, on) {
    var wrap = el(doc, "label", "board-pick mono", label + " ");
    var sel = el(doc, "select", "board-select");
    sel.addEventListener("change", function () { on(sel.value); });
    wrap.appendChild(sel);
    bar.appendChild(wrap);
    return sel;
  }

  function fill(doc, sel, words, now) {
    if (sel.boardWords !== words.join("\n")) {
      clear(sel);
      words.forEach(function (w) {
        var o = el(doc, "option", "", w);
        o.value = w;
        sel.appendChild(o);
      });
      sel.boardWords = words.join("\n");
    }
    sel.value = now;
  }

  // next is the choice after (or before) the one in force, wrapping round the server's list.
  function next(words, now, by) {
    var i = words.indexOf(now);
    return words[(i + by + words.length) % words.length];
  }

  // build makes the board's fixed parts once: the controls, the header and the body. They live
  // across reads, so the filter box keeps its text and its focus while the Edge changes under it.
  function build(doc, host, ui) {
    clear(host);
    var bar = el(doc, "div", "board-bar");
    var filter = el(doc, "input", "board-filter mono");
    filter.type = "search";
    filter.setAttribute("aria-label", "filter the devices");
    filter.setAttribute("placeholder", "/ filter");
    filter.addEventListener("input", function () { ui.opts.change({ filter: filter.value }); });
    bar.appendChild(filter);
    var wipe = el(doc, "button", "board-btn mono", "clear");
    wipe.type = "button";
    wipe.addEventListener("click", function () { filter.value = ""; ui.opts.change({ filter: "" }); });
    bar.appendChild(wipe);
    ui.filter = filter;
    ui.wipe = wipe;
    ui.sort = pick(doc, bar, "sort", function (v) { ui.opts.change({ sort: v }); });
    ui.group = pick(doc, bar, "group", function (v) { ui.opts.change({ group: v }); });
    ui.tint = pick(doc, bar, "tint", function (v) { ui.opts.change({ tint: v }); });
    ui.sizes = el(doc, "span", "board-sizes mono");
    ui.sizes.setAttribute("aria-label", "size");
    bar.appendChild(ui.sizes);
    ui.numbers = el(doc, "button", "board-btn mono", "numbers");
    ui.numbers.type = "button";
    ui.numbers.addEventListener("click", function () { ui.opts.numbers(); });
    bar.appendChild(ui.numbers);
    host.appendChild(bar);
    ui.head = el(doc, "div", "scene-head mono");
    host.appendChild(ui.head);
    ui.strip = el(doc, "div", "scene-bar");
    host.appendChild(ui.strip);
    ui.body = el(doc, "div", "board-body");
    host.appendChild(ui.body);
    ui.legend = el(doc, "div", "scene-legend mono");
    host.appendChild(ui.legend);
    // The terminal's letters, when the board has the focus and a text box or a list does not.
    host.addEventListener("keydown", function (e) { keys(ui, e); });
  }

  function keys(ui, e) {
    var res = ui.res, t = e.target || {};
    if (!res || t === ui.filter || t === ui.sort || t === ui.group || t === ui.tint) return;
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    var o = ui.opts;
    switch (e.key) {
      case "/": ui.filter.focus(); break;
      case ">": o.change({ sort: next(res.sorts, res.sort, 1) }); break;
      case "<": o.change({ sort: next(res.sorts, res.sort, -1) }); break;
      case "w": o.change({ group: next(res.groupings, res.group, 1) }); break;
      case "t": o.change({ tint: next(res.tints, res.tint, 1) }); break;
      case "z": o.size(next([""].concat(res.sizes), res.saved_size, 1)); break;
      case "m": o.numbers(); break;
      case "d": if (o.report) o.report(); break;
      default: return;
    }
    e.preventDefault();
  }

  function sizeButton(doc, ui, word, value, on) {
    var b = el(doc, "button", "board-btn mono" + (on ? " board-btn-on" : ""), word);
    b.type = "button";
    b.setAttribute("data-size", value);
    b.setAttribute("aria-pressed", on ? "true" : "false");
    b.addEventListener("click", function () { ui.opts.size(value); });
    ui.sizes.appendChild(b);
    return b;
  }

  // focused is the mark (attr) of the element inside box that has the focus, or null.
  function focused(doc, box, attr) {
    var a = doc.activeElement;
    return a && a.getAttribute && box.contains(a) ? a.getAttribute(attr) : null;
  }

  // device draws one device. Every part is made for every device: the stylesheet shows the parts
  // that the server's form calls for, so no form is named here.
  function device(doc, ui, dev) {
    var e = el(doc, dev.id ? "button" : "span", "board-dev board-" + dev.form + " scene-state-" + dev.state + " board-tint-" + dev.tint +
      (dev.id && dev.id === ui.opts.selected ? " board-selected" : ""));
    var says = dev.name + ", " + dev.word;
    e.title = says + ", " + dev.does;
    e.setAttribute("aria-label", says);
    if (dev.id) {
      e.type = "button";
      e.setAttribute("data-id", dev.id);
      e.addEventListener("click", function () { ui.opts.select(dev.id); });
    }
    e.appendChild(el(doc, "span", "board-shape", dev.cell));
    e.appendChild(el(doc, "b", "board-name", dev.name));
    if (dev.why) e.appendChild(el(doc, "span", "board-why", dev.why));
    e.appendChild(el(doc, "span", "board-does", dev.does));
    if (dev.reading) e.appendChild(el(doc, "span", "board-reading", dev.reading));
    return e;
  }

  // render draws the board the server sent. opts: { selected, numbersOn, select(id), change(patch),
  // size(value), numbers(), report(), filter }. size("") asks for auto. filter is what the owner
  // last asked for, which an answer still on its way may not be for. No answer hides the board.
  function render(doc, host, res, opts) {
    if (!res || !res.groups) { host.hidden = true; return; }
    host.hidden = false;
    var ui = host.boardUI;
    if (!ui) { ui = host.boardUI = { opts: opts }; build(doc, host, ui); }
    ui.opts = opts;
    ui.res = res;

    // The controls show what is in force. A box being typed in is never overwritten.
    if (doc.activeElement !== ui.filter) ui.filter.value = opts.filter != null ? opts.filter : res.filter;
    // A read that changed nothing redraws nothing, so what is under the owner's hands stays put.
    var drawn = JSON.stringify([res, opts.selected, opts.numbersOn]);
    if (drawn === ui.drawn) return;
    ui.drawn = drawn;
    ui.filter.setAttribute("maxlength", String(res.max_filter));
    fill(doc, ui.sort, res.sorts, res.sort);
    fill(doc, ui.group, res.groupings, res.group);
    fill(doc, ui.tint, res.tints, res.tint);
    // A redraw gives the focus back to the size or the device that had it.
    var hadSize = focused(doc, ui.sizes, "data-size");
    clear(ui.sizes);
    [""].concat(res.sizes).forEach(function (s) {
      var b = sizeButton(doc, ui, s ? s.toUpperCase() : "auto", s, res.saved_size === s);
      if (s === hadSize) b.focus();
    });
    ui.numbers.className = "board-btn mono" + (opts.numbersOn ? " board-btn-on" : "");
    ui.numbers.setAttribute("aria-pressed", opts.numbersOn ? "true" : "false");

    clear(ui.head);
    ui.head.appendChild(el(doc, "b", "", "YOUR EDGE"));
    ui.head.appendChild(el(doc, "span", "scene-total", " " + res.total_words));
    clear(ui.strip);
    res.counts.forEach(function (c) {
      var n = el(doc, "span", "scene-count scene-state-" + c.state, " " + c.cell + c.n);
      n.title = c.n + " " + c.word;
      ui.head.appendChild(n);
      if (!c.bar) return;
      var seg = el(doc, "span", "scene-seg scene-state-" + c.state);
      seg.style.flexGrow = String(c.n);
      seg.title = c.n + " " + c.word;
      ui.strip.appendChild(seg);
    });
    if (res.shown_words) ui.head.appendChild(el(doc, "span", "board-shown", " " + res.shown_words));
    ui.head.appendChild(el(doc, "span", "board-size", " " + res.size_words));

    var had = focused(doc, ui.body, "data-id"), keep = null;
    clear(ui.body);
    ui.body.className = "board-body board-size-" + res.size;
    clear(ui.legend);
    if (opts.numbersOn) {
      var nums = el(doc, "div", "board-numbers mono");
      nums.appendChild(el(doc, "div", "board-number", res.numbers.share));
      nums.appendChild(el(doc, "div", "board-number", res.numbers.models));
      if (res.numbers.load) nums.appendChild(el(doc, "div", "board-number", res.numbers.load));
      if (res.numbers.hottest) nums.appendChild(el(doc, "div", "board-number", res.numbers.hottest));
      nums.appendChild(el(doc, "div", "board-number board-loudest", res.numbers.loudest));
      if (res.numbers.more) nums.appendChild(el(doc, "div", "board-number", res.numbers.more));
      if (res.numbers.nearby) nums.appendChild(el(doc, "div", "board-number", res.numbers.nearby));
      ui.body.appendChild(nums);
      return;
    }
    if (res.empty) ui.body.appendChild(el(doc, "div", "board-empty mono", res.empty));
    res.groups.forEach(function (g) {
      var box = el(doc, "div", "board-group");
      if (g.word) {
        var h = el(doc, "div", "board-group-head mono");
        if (g.cell) h.appendChild(el(doc, "span", "scene-state-" + g.state, g.cell + " "));
        h.appendChild(el(doc, "b", "", g.word));
        h.appendChild(el(doc, "span", "scene-total", " " + g.count));
        box.appendChild(h);
      }
      var wall = el(doc, "div", "board-wall");
      g.devices.forEach(function (dev) {
        var e = device(doc, ui, dev);
        wall.appendChild(e);
        if (had && dev.id === had) keep = e;
      });
      box.appendChild(wall);
      ui.body.appendChild(box);
    });
    if (keep) keep.focus(); // once it is on the page: an element that is not cannot take the focus
    res.legend.forEach(function (l) {
      ui.legend.appendChild(el(doc, "span", "scene-state-" + l.state, l.cell + " " + l.word));
    });
  }

  // fail shows why the board could not be read, where the board would be. An Edge that could not
  // be read is never drawn as an empty board.
  function fail(doc, host, message) {
    host.hidden = false;
    var ui = host.boardUI;
    if (!ui) { clear(host); host.appendChild(el(doc, "div", "report-error mono", message)); return; }
    // Nothing from before the failure is left standing, and the letters do nothing until a board is read.
    ui.res = ui.drawn = null;
    [ui.head, ui.strip, ui.legend, ui.body].forEach(clear);
    ui.body.appendChild(el(doc, "div", "report-error mono", message));
  }

  // controller keeps what the owner asked for and asks the server for the board. It holds no rule
  // of the board: it knows when to ask, and that the newest answer wins. Nothing here is saved, so
  // a page opened again starts from the server's defaults. env is the page's: { get(url),
  // post(url, body), draw(res, view), fail(message), hide(), error(e), width(), now(), setTimeout,
  // clearTimeout, every, pause, narrow, wide }. view is what render's opts need from here.
  function controller(env) {
    var keys = ["filter", "sort", "group", "tint"];
    var ask = {}, numbersOn = false, at = 0, seq = 0, res = null, wait = null, busy = false, edge = null;
    keys.forEach(function (k) { ask[k] = ""; });

    // size is the size a page this wide gets when the owner saved none: the smallest of the
    // server's sizes on a narrow page, the largest on a wide one. "" when a size is saved.
    function size(scene) {
      var sizes = scene.sizes || [];
      if (scene.saved_size || !sizes.length) return "";
      var w = env.width();
      return sizes[w < env.narrow ? 0 : (w < env.wide ? Math.floor((sizes.length - 1) / 2) : sizes.length - 1)];
    }

    function draw() {
      if (!res) return;
      env.draw(res, { numbersOn: numbersOn, filter: ask.filter, change: change, size: save,
        numbers: function () { numbersOn = !numbersOn; draw(); } });
    }

    // load is called with each snapshot of the Edge (d), and with now set when the owner changed
    // something. Between reads, while the owner is still typing, and while an answer is on its
    // way, the last answer is drawn again.
    function load(d, now) {
      edge = d;
      if (!d || !d.scene || !d.scene.large) {
        // A small Edge is the scene: an answer still on its way is dropped.
        seq++; busy = false; at = 0; res = null;
        env.hide();
        return;
      }
      if (!now && (busy || wait || env.now() - at < env.every)) { draw(); return; }
      at = env.now();
      busy = true;
      var mine = ++seq; // an older answer never replaces a newer one
      var q = keys.map(function (k) { return k + "=" + encodeURIComponent(ask[k]); });
      var auto = size(d.scene);
      if (auto) q.push("size=" + encodeURIComponent(auto), "auto=1");
      env.get("/api/edge/board?" + q.join("&")).then(function (answer) {
        if (mine !== seq) return;
        busy = false;
        res = answer;
        draw();
      }, function (e) {
        // An Edge that could not be READ is an error where the board would be, never an empty board.
        if (mine !== seq) return;
        busy = false;
        res = null;
        env.fail(e.message);
      });
    }

    // change asks again with what the owner picked. Typing waits for a pause, so a word typed
    // quickly is asked for once.
    function change(patch) {
      keys.forEach(function (k) { if (patch[k] !== undefined) ask[k] = patch[k]; });
      env.clearTimeout(wait);
      wait = env.setTimeout(function () {
        wait = null;
        if (edge) load(edge, true);
      }, patch.filter === undefined ? 0 : env.pause);
    }

    // save saves the size the owner picked: the terminal's saved size. "" clears it (auto).
    function save(value) {
      env.post("/api/edge/board/size", { size: value || "auto" }).then(function (r) {
        if (!edge || !edge.scene) return;
        edge.scene.saved_size = (r && r.saved_size) || "";
        load(edge, true);
      }, env.error);
    }

    return { load: load };
  }

  var api = { render: render, fail: fail, controller: controller };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleEdgeBoard = api;
  }
})(this);
