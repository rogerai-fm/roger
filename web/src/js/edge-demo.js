/* The field demo (research-edge-demo.html, 2026-11-29, founder ask).
 *
 * A copy of the field console that ran live on our lab machine (our internal
 * edge-demo tool), playing a recording of that run instead of asking the models. The
 * recording (data/edge-demo-replay.json, written by record_replay.py there) holds one tape per
 * case: every second of site state (only what changed), the camera frame each camera showed
 * (assets/edge-demo/cam/), Wave Giga's answers to the questions the chat offers at the end of
 * the tape, and exactly what Giga read when it answered. Nothing here calls a model: every
 * verdict and answer on screen is what the model said at that second of the recording.
 *
 * The console is built here and only here; the page gives it a [data-edge-demo] mount. Clicks
 * go through data-act (the site's CSP runs no inline handlers). Colours are the zone's tokens
 * (edge-demo.css), set as classes or as var() in a style.
 */
(function () {
  "use strict";
  var root = document.querySelector("[data-edge-demo]");
  if (!root) return;
  var SRC = root.getAttribute("data-src") || "/data/edge-demo-replay.json";
  var CAMDIR = root.getAttribute("data-cams") || "/assets/edge-demo/cam/";

  var REC = null, TAPE = null, I = 0, S = null, LIVES = {}, ACK = {}, PLAY = true, timer = null;
  var SEL = { t: "pad", pad: 7 }, VPAD = 7, CHAT = [];
  var $ = function (id) { return root.querySelector("#ed-" + id); };
  var pad2 = function (n) { return String(n).padStart(2, "0"); };
  var esc = function (t) { return String(t == null ? "" : t).replace(/[&<>"]/g, function (c) { return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]; }); };
  var LBL = { none: "healthy", stuck: "stuck", railed: "pinned", dropout: "dropout", noisy: "noisy", drifting: "drifting", unsure: "unsure", abstain: "unsure" };
  var cls = function (l) { return l === "none" ? "lab-ok" : l === "drifting" ? "lab-drf" : (!l || l === "unsure" || l === "abstain") ? "lab-uns" : "lab-flt"; };
  var WORD = { ok: "ON AIR", sensor: "SENSOR", watch: "WATCH", machine: "TROUBLE", leak: "LEAK?", fire: "SMOKE", starting: "STARTING" };
  var CASEN = { sensor: "sensor fault", machine: "machine fault", leak: "leak", smoke: "smoke on camera" };
  var KEYCASE = { "1": "normal", "2": "sensor", "3": "machine", "4": "leak", "5": "smoke" };
  var hot = function (k) { return k === "machine" || k === "leak" || k === "fire"; };
  var COL = function (k) { return hot(k) ? "var(--ed-red)" : (k === "sensor" || k === "watch") ? "var(--ed-amber)" : k === "starting" ? "var(--ed-ter)" : "var(--ed-green)"; };
  // The recording labels every pad's node "Raspberry Pi class". In the layout the page describes, only
  // pad 7 is a Raspberry Pi; one computer reads the other pads from Prometheus. The label is applied
  // here, so the recording stays as record_replay.py wrote it. What it ran on is in the same string.
  var hwOf = function (p) { return p.pad === 7 ? p.hw : String(p.hw || "").replace("Raspberry Pi class", "Computer reading Prometheus"); };
  var mg = function (m) { return (m > 0 ? "+" : "") + m.toFixed(1); };
  var img = function (c) { return CAMDIR + c.img + ".webp"; };
  var act = function (a, arg, extra) { return ' data-act="' + a + '"' + (arg != null ? ' data-arg="' + esc(arg) + '"' : "") + (extra || ""); };

  /* ---- the skeleton --------------------------------------------------------------------- */
  function skeleton() {
    var tapes = REC.tapes.map(function (t) {
      return '<button type="button" class="tapebtn"' + act("tape", t.id) + ' aria-pressed="false" data-tape="' + t.id + '">' + esc(t.title) + "</button>";
    }).join("");
    root.innerHTML =
      '<div class="topbar"><div><span class="brand">Roger<i></i></span><span class="callsign">field-f1-gateway</span></div>' +
      '<div class="tabs" role="tablist" aria-label="Console view"><button type="button" class="tab on" role="tab" aria-selected="true"' + act("tab", "edge") + ' data-t="edge">EDGE</button>' +
      '<button type="button" class="tab" role="tab" aria-selected="false"' + act("tab", "chat") + ' data-t="chat">CHAT</button>' +
      '<span class="recb"><i></i>RECORDED ' + esc(REC.recorded) + "</span></div></div>" +
      '<div class="tapes" role="group" aria-label="Recorded cases"><span class="lab">PLAY A RECORDED CASE</span>' + tapes +
      '<span class="tapepos"><progress id="ed-prog" max="1" value="0" aria-label="Position in the recording"></progress><span id="ed-pos"></span>' +
      '<button type="button" class="linkb"' + act("playpause") + ' id="ed-pp">pause</button><button type="button" class="linkb"' + act("restart") + ">from the start</button></span></div>" +

      '<div class="edgep" id="ed-edge"><div class="wrapc">' +
      '<div class="head"><div>' +
      '<div class="h2"><span class="dash"></span><span class="lab">EDGE</span><span>FIELD F1 &middot; LOCAL ROOT &middot; NO INTERNET</span><span class="mut">&middot; 11 nodes &middot; 56 sensors &middot; 3 cameras</span></div>' +
      '<p class="muted small desc">Every sensor has a Wave Pico reading it. Pico passes what it is not sure about, as text, to Wave Nano on the gateway. Pad cameras send their pictures to a second Nano built for images, Nano Vision. Wave Giga on the office server answers questions in CHAT. Click any node, tile, camera or row to see it.</p>' +
      '<div class="sim">RECORDED FROM A LIVE RUN &middot; SIMULATED SENSOR DATA &middot; REAL CAMERA FRAMES. <span>Pico, Nano, Nano Vision and Giga were running on one lab machine; every verdict and answer here is what a model said at that second.</span></div>' +
      '</div><div class="clockbox"><div class="muted small mono lab">SITE TIME</div><div class="clock" id="ed-clock">--:--</div>' +
      '<div class="muted small mono">keys 1 to 5 play a case on the selected pad &middot; <button type="button" class="linkb"' + act("tape", "normal") + ">reset all</button></div></div></div>" +

      '<div class="strip">' +
      '<div><div class="l">READ ON SITE</div><div class="n" id="ed-s-read">0</div></div>' +
      '<div><div class="l">SENT OFF SITE</div><div class="n" id="ed-s-sent">0</div></div>' +
      '<div><div class="l">PICO READS</div><div class="n" id="ed-s-pico">0</div></div>' +
      '<div><div class="l">NANO DECISIONS</div><div class="n" id="ed-s-nano">0</div></div>' +
      '<div><div class="l">CAMERA FRAMES</div><div class="n" id="ed-s-vis">0</div></div>' +
      '<div><div class="l">GIGA ANSWERS</div><div class="n" id="ed-s-giga">0</div></div>' +
      '<div><div class="l">STANDING CALLS</div><div class="n" id="ed-s-calls">0</div></div></div>' +

      '<div class="stage"><div class="graph"><svg id="ed-graph" viewBox="0 0 680 400" role="img" aria-label="The field: Wave Giga, the two Nanos, eight pads and their cameras"></svg>' +
      '<div class="legend">click a node &middot; <span class="lg-txt">solid: text</span> &middot; <span class="lg-img">dashed: images</span> &middot; marks: se sense &middot; cl classify &middot; ad adjudicate &middot; vi vision &middot; an answer &middot; <span class="lg-red">&#9650;</span> standing call</div></div>' +
      '<div class="card" id="ed-detail"></div></div>' +

      '<h3>Cameras <span class="sel" id="ed-cam-title"></span></h3>' +
      '<p class="muted small">Each pad camera sends one frame a minute of site time to Nano Vision. You see the frame it received, the 6 crops it was cut into with the answer for each, and the question it was asked. Click a camera for exactly what was sent.</p>' +
      '<div class="sim">REAL CAMERA FRAMES, REPLAYED: <span>public wildfire cameras, not oil and gas sites. The data credit is under the console.</span></div>' +
      '<div class="cams" id="ed-cams"></div>' +

      "<h3>Andon</h3>" +
      '<p class="muted small">The field in two seconds: one tile per pad, one word, one colour, and its standing call.</p>' +
      '<div class="andon" id="ed-andon"></div><p class="rack" id="ed-rack"></p>' +

      '<h3>Sensors <span class="sel" id="ed-sens-title"></span></h3>' +
      '<p class="muted small">A reading every 5 s of site time; Pico reads the last 96. Click a verdict to see exactly what each model read. Pick a pad: <span class="seg" id="ed-padseg"></span></p>' +
      '<div class="scrollx" tabindex="0"><table class="dt"><thead><tr><th>SENSOR</th><th class="num">NOW</th><th>LAST 8 MIN</th><th class="num">SLOPE /MIN</th><th>PICO</th><th>NANO</th><th>CHECK</th><th>COUNTS AS</th></tr></thead><tbody id="ed-sensors"></tbody></table></div>' +

      "<h3>Metrics &middot; all pads</h3>" +
      '<p class="muted small">Every sensor on the field, its latest value, coloured by what the models say about it. Click a row to open that pad.</p>' +
      '<div class="scrollx" tabindex="0"><table class="dt"><thead id="ed-fleethead"></thead><tbody id="ed-fleet"></tbody></table></div>' +

      "<h3>Trouble</h3>" +
      '<p class="muted small" id="ed-trouble-head">Standing calls, priority first. Roger acknowledges.</p>' +
      '<div class="scrollx" tabindex="0"><table class="dt"><thead><tr><th>PRI</th><th>SINCE</th><th>UNIT</th><th>CALL</th><th>NOW</th><th>ACKNOWLEDGED</th><th></th></tr></thead><tbody id="ed-trouble"></tbody></table></div>' +

      "<h3>Events</h3>" +
      '<p class="muted small">What happened on this Edge, newest first. Each one is a message that left the site.</p>' +
      '<div class="scrollx" tabindex="0"><table class="dt"><thead><tr><th>AT</th><th>UNIT</th><th>WHAT</th><th class="num">BYTES</th></tr></thead><tbody id="ed-events"></tbody></table></div>' +

      "<h3>Nodes</h3>" +
      '<div class="scrollx" tabindex="0"><table class="dt"><thead><tr><th>NODE</th><th>KIND</th><th>MODEL</th><th>CAPS</th><th>RAN ON, FOR THIS RECORDING</th></tr></thead><tbody>' +
      '<tr class="click"' + act("pick", "pad:7") + "><td>pico-pad07</td><td>Raspberry Pi</td><td>Wave Pico 293M</td><td>se cl</td><td>lab CPU, 8 threads, standing in for the Pi</td></tr>" +
      '<tr class="click"' + act("pick", "pad:3") + "><td>pico-pad03 &hellip; pad10</td><td>one computer, reading Prometheus</td><td>Wave Pico 293M</td><td>se cl</td><td>one lab GPU standing in for that computer</td></tr>" +
      '<tr class="click"' + act("pick", "nano") + "><td>nano-gw</td><td>Jetson Orin</td><td>Wave Nano 1.45B</td><td>ad</td><td>one lab GPU standing in for the Orin</td></tr>" +
      '<tr class="click"' + act("pick", "vision") + "><td>nano-vision</td><td>Jetson Orin</td><td>Wave Nano-VL, fire module</td><td>vi</td><td>one RTX PRO 4500 standing in for the Orin</td></tr>" +
      '<tr class="click"' + act("scroll", "cams") + "><td>cam-pad04, 07, 09</td><td>IP camera &times; 3</td><td>none</td><td>se</td><td>replayed public wildfire camera frames</td></tr>" +
      '<tr class="click"' + act("pick", "giga") + "><td>giga-office</td><td>RTX PRO 4500 server</td><td>Wave Giga 27B</td><td>an</td><td>our lab's RTX PRO 6000 (the model, 16.5 GB, fits one RTX PRO 4500)</td></tr>" +
      "<tr><td>micro-office</td><td>RTX PRO 4500 server</td><td>Wave Micro 7 to 8B</td><td>an</td><td>in training, not shown</td></tr>" +
      "</tbody></table></div>" +
      '<p class="foot">Wave Giga is a fine-tune of an open Apache-2.0 model; Pico and Nano are trained from scratch; Nano-VL adds an open Apache-2.0 vision tower to Nano. The procedure the assistant reads is a sample written for this demo.</p>' +
      "</div></div>" +

      '<div class="chatp" id="ed-chat" hidden><div class="chatwrap">' +
      '<div class="thread" id="ed-thread" aria-live="polite"></div><div class="chips" id="ed-chips"></div>' +
      '<div class="box"><p>These questions were asked at the end of this case, with the answers Wave Giga gave while we recorded. On a live call you type your own, and pick the fault.</p>' +
      '<div class="boxrow"><span class="model"><i></i>wave-giga-27b &middot; Q4_K_M</span>' +
      '<a class="btn sm pri" data-lets-talk="demo" aria-expanded="false" href="mailto:labs@rogerai.fm?subject=Live%20demo%20on%20real%20hardware">Book a live demo</a></div></div>' +
      '<div class="route">route <b>direct to this site\'s server</b> &middot; reads <b>the Pico, Nano and Nano Vision verdicts for all 8 pads + the site procedure</b> &middot; cost <b>nothing, not metered</b><br>runs on site &middot; nothing leaves the field &middot; the assistant reads and recommends, it never operates a unit &middot; <button type="button" class="linkb"' + act("context") + '>see exactly what it read</button> &middot; <button type="button" class="linkb"' + act("clearchat") + ">clear</button></div>" +
      "</div></div>" +

      '<dialog id="ed-dlg" aria-label="Detail"><div id="ed-dlgbody"></div><button type="button" class="btn gap"' + act("close") + ">Close</button></dialog>" +
      '<div class="toast" id="ed-toast" role="status"></div>';
  }

  /* ---- playback ------------------------------------------------------------------------- */
  function apply(f) {
    for (var k in f) {
      if (k === "live") {
        for (var p in f.live) {
          var prev = {}; (LIVES[p] || []).forEach(function (r) { prev[r.name] = r.series; });
          // a series is stored as its new readings (sa) with sk dropped from the front (export_replay.py)
          LIVES[p] = f.live[p].map(function (r) {
            if (r.series || !r.sa) return r;
            var o = Object.assign({}, r); o.series = (prev[r.name] || []).slice(r.sk).concat(r.sa); return o;
          });
        }
      }
      else S[k] = f[k];
    }
  }
  function seek(i) {
    S = {}; LIVES = {};
    for (var k = 0; k <= i; k++) apply(TAPE.frames[k]);
    I = i;
  }
  function setTape(id, quiet) {
    var t = REC.tapes.find(function (x) { return x.id === id; });
    if (!t) return;
    TAPE = t; ACK = {}; seek(0); PLAY = true;
    VPAD = t.pad;
    SEL = t.case === "smoke" ? { t: "cam", pad: t.pad } : { t: "pad", pad: t.pad };
    root.querySelectorAll("[data-tape]").forEach(function (b) { b.setAttribute("aria-pressed", b.getAttribute("data-tape") === id ? "true" : "false"); });
    clearChat();
    if (!quiet) toast(t.case === "normal" ? "all pads reset: a normal night" : t.case === "smoke" ? "camera on pad " + pad2(t.pad) + " replays a fire; Nano Vision reads each frame" : CASEN[t.case] + " on pad " + pad2(t.pad) + ", as recorded");
    render();
  }
  function step() {
    if (!PLAY || document.hidden || !TAPE) return;
    if (I < TAPE.frames.length - 1) { I++; apply(TAPE.frames[I]); if (!HOLD || Date.now() - HOLD > 3000) render(); else pos(); }
    else { PLAY = false; pos(); }
  }
  function pos() {
    var n = TAPE.frames.length - 1;
    $("prog").value = n ? I / n : 1;
    var end = I >= n;
    $("pos").textContent = end ? "end of the recording" + (TAPE.case === "normal" ? "" : ", the call stands") : (I + "s of " + n + "s");
    $("pp").textContent = end ? "play again" : PLAY ? "pause" : "play";
  }
  var HOLD = 0;
  // A render rebuilds most controls. Note the focused one by what it does (data-act, data-arg)
  // and the region it sits in, and focus its rebuilt twin afterwards, so the keyboard keeps its place.
  function focusKey() {
    var f = document.activeElement;
    if (!f || f === root || !root.contains(f) || !f.hasAttribute("data-act")) return null;
    var region = f.closest("[id^='ed-']");
    return { act: f.getAttribute("data-act"), arg: f.getAttribute("data-arg"), region: region ? region.id : null, el: f };
  }
  function refocus(k) {
    if (!k || root.contains(k.el) && document.activeElement === k.el) return;
    var scope = (k.region && root.querySelector("#" + k.region)) || root;
    var cands = scope.querySelectorAll('[data-act="' + k.act + '"]');
    for (var i = 0; i < cands.length; i++) {
      if (cands[i].getAttribute("data-arg") === k.arg) { cands[i].focus({ preventScroll: true }); return; }
    }
  }
  root.addEventListener("pointerdown", function () { HOLD = Date.now(); }, true);
  root.addEventListener("pointerup", function () { setTimeout(function () { HOLD = 0; }, 120); }, true);

  function state() {
    var s = S;
    s.sel = VPAD;
    s.live = LIVES[String(VPAD)] || [];
    s.question = REC.question;
    s.tile_names = REC.tile_names;
    return s;
  }
  function tapeFor(kase, pad) {
    return REC.tapes.find(function (t) { return t.case === kase && (kase === "normal" || t.pad === pad); });
  }
  function caseButtons(p, c) {
    var out = "", have = false;
    [["sensor", "2", "amb"], ["machine", "3", "red"], ["leak", "4", "red"], ["smoke", "5", "red"]].forEach(function (x) {
      var t = tapeFor(x[0], p.pad);
      if (t) { have = true; out += '<button type="button" class="btn sm ' + x[2] + '"' + act("tape", t.id) + ">" + x[1] + " &middot; " + CASEN[x[0]] + "</button>"; }
    });
    out += '<button type="button" class="btn sm"' + act("tape", "normal") + ">1 &middot; reset</button>";
    var rec = REC.tapes.filter(function (t) { return t.case !== "normal"; }).map(function (t) { return CASEN[t.case] + " on pad " + pad2(t.pad); }).join(", ");
    return '<div class="lab">' + (have ? "PLAY A RECORDED CASE ON THIS PAD" : "RECORDED CASES") + "</div>" + out +
      '<p class="note">Recorded: ' + rec + (c ? "" : ". This pad has no camera; cameras are on pads 4, 7 and 9") + '. On a live call, any fault on any pad. <a class="linkb" data-lets-talk="demo" aria-expanded="false" href="mailto:labs@rogerai.fm?subject=Live%20demo%20on%20real%20hardware">Book a live demo</a></p>';
  }

  /* ---- drawing -------------------------------------------------------------------------- */
  function spark(a, c, lo, hi) {
    if (!a || a.length < 2) a = [0, 0];
    var w = 160, h = 24, mn = lo != null ? lo : Math.min.apply(null, a), mx = hi != null ? hi : Math.max.apply(null, a), sp = (mx - mn) || 1;
    return '<svg class="spark" viewBox="0 0 ' + w + " " + h + '" preserveAspectRatio="none" aria-hidden="true"><polyline style="fill:none;stroke:' + (c || "var(--ed-blue)") + '" stroke-width="1.2" points="' +
      a.map(function (y, i) { return (i / (a.length - 1) * w).toFixed(1) + "," + (h - 2 - (y - mn) / sp * (h - 4)).toFixed(1); }).join(" ") + '"/></svg>';
  }
  function fmtB(n) { return n > 1e6 ? (n / 1e6).toFixed(1) + " <small>MB</small>" : n > 1e3 ? (n / 1e3).toFixed(1) + " <small>KB</small>" : n + " <small>B</small>"; }
  var ST = function (k, v) { return ' style="' + k + ":" + v + '"'; };
  function txt(x, y, c, size, s, anchor) { return '<text x="' + x + '" y="' + y + '"' + ST("fill", c) + ' font-size="' + size + '"' + (anchor ? ' text-anchor="' + anchor + '"' : "") + ">" + s + "</text>"; }

  function graph(s) {
    var g = "", giga = [340, 48], nano = [230, 152], vis = [500, 152], py = 262;
    var xs = s.pads.map(function (p, i) { return 48 + i * 83; });
    var selN = SEL.t === "pad" ? SEL.pad : null;
    var camPads = {}; (s.cams || []).forEach(function (c) { camPads[c.pad] = 1; });
    var line = function (a, b, c, w, extra) { return '<line x1="' + a[0] + '" y1="' + a[1] + '" x2="' + b[0] + '" y2="' + b[1] + '"' + ST("stroke", c) + ' stroke-width="' + w + '"' + (extra || "") + "/>"; };
    g += line(giga, nano, "var(--ed-line2)", 1.5) + line(giga, vis, "var(--ed-line2)", 1.5);
    s.pads.forEach(function (p, i) { var h = hot(p.kind) && p.kind !== "fire"; g += line(nano, [xs[i], py], h ? "var(--ed-red)" : "color-mix(in srgb, var(--ed-nano) 45%, var(--ed-bg))", h ? 2 : 1); });
    (s.cams || []).forEach(function (c) {
      var i = s.pads.findIndex(function (p) { return p.pad === c.pad; }), x = xs[i] + 20, y = py, f = c.confirmed === "smoke", col = f ? "var(--ed-red)" : "var(--ed-vis)";
      g += '<line x1="' + vis[0] + '" y1="' + vis[1] + '" x2="' + x + '" y2="' + y + '"' + ST("stroke", col) + ' stroke-width="' + (f ? 2 : 1.3) + '" stroke-dasharray="5 4"/>';
      g += '<g class="nd"' + act("pick", "cam:" + c.pad) + '><rect x="' + (x - 7) + '" y="' + (y - 5) + '" width="14" height="10" rx="2" style="fill:var(--ed-bg);stroke:' + col + '" stroke-width="1.5"/><circle cx="' + x + '" cy="' + y + '" r="2.4"' + ST("fill", col) + "/><title>cam-pad" + pad2(c.pad) + ": " + (f ? "smoke" : "no smoke") + "</title></g>";
    });
    g += txt((nano[0] + xs[0]) / 2 - 18, (nano[1] + py) / 2, "var(--ed-nano)", 9.5, "txt");
    g += txt(vis[0] + 46, (vis[1] + py) / 2 - 4, "var(--ed-vis)", 9.5, "img");
    var iv = s.pads.findIndex(function (p) { return p.pad === VPAD; });
    s.live.forEach(function (r, k) {
      var sx = xs[iv] - 60 + k * 20, lab = r.confirmed || r.final;
      var c = lab === "none" ? "var(--ed-green)" : lab === "drifting" ? "var(--ed-red)" : lab && lab !== "unsure" ? "var(--ed-amber)" : "var(--ed-ter)";
      g += '<line x1="' + xs[iv] + '" y1="' + py + '" x2="' + sx + '" y2="342" style="stroke:var(--ed-line2)" stroke-dasharray="2 3"/><circle cx="' + sx + '" cy="346" r="4.5"' + ST("fill", c) + "><title>" + esc(r.name) + ": " + (lab ? LBL[lab] : "reading") + "</title></circle>";
    });
    g += txt(xs[iv], 374, "var(--ed-sec)", 10, "pad " + pad2(VPAD) + " sensors &#183; se" + (camPads[VPAD] ? " &#183; camera" : ""), "middle");
    var node = function (arg, x, y, c, r, l1, l2, l3, sel) {
      return '<g class="nd"' + act("pick", arg) + '><circle class="halo" cx="' + x + '" cy="' + y + '" r="' + (r + 9) + '"' + ST("fill", c) + ' opacity="' + (sel ? 0.28 : 0) + '"/>' +
        '<circle cx="' + x + '" cy="' + y + '" r="' + r + '" style="fill:var(--ed-bg);stroke:' + c + '" stroke-width="2"/><circle cx="' + x + '" cy="' + y + '" r="' + (r - 4) + '"' + ST("fill", c) + ' opacity=".9"/>' +
        (sel ? '<circle cx="' + x + '" cy="' + y + '" r="' + (r + 6) + '" style="fill:none;stroke:var(--ed-blue)" stroke-dasharray="3 3"/>' : "") +
        txt(x, y - r - 17, "var(--ed-ink)", 11, l1, "middle") + txt(x, y - r - 5, "var(--ed-sec)", 9.5, l2, "middle") +
        (l3 ? txt(x, y + r + 15, c, 9.5, l3, "middle") : "") + "</g>";
    };
    g += node("giga", giga[0], giga[1], "var(--ed-giga)", 11, "giga-office", "Wave Giga 27B &#183; office server", "", SEL.t === "giga");
    g += txt(giga[0] + 22, giga[1] + 4, "var(--ed-sec)", 10, "an");
    g += node("nano", nano[0], nano[1], "var(--ed-nano)", 11, "nano-gw", "Wave Nano 1.45B &#183; Jetson Orin", "text in", SEL.t === "nano");
    g += txt(nano[0] + 22, nano[1] + 4, "var(--ed-sec)", 10, "ad");
    var vf = (s.cams || []).some(function (c) { return c.confirmed === "smoke"; });
    g += node("vision", vis[0], vis[1], vf ? "var(--ed-red)" : "var(--ed-vis)", 11, "nano-vision", "Wave Nano-VL &#183; Jetson Orin", vf ? "&#9650; smoke" : "images in", SEL.t === "vision" || SEL.t === "cam");
    g += txt(vis[0] + 22, vis[1] + 4, "var(--ed-sec)", 10, "vi");
    s.pads.forEach(function (p, i) {
      g += node("pad:" + p.pad, xs[i], py, COL(p.kind), p.pad === 7 ? 10 : 8, "pad " + pad2(p.pad), p.pad === 7 ? "Pi &#183; CPU" : "computer",
        hot(p.kind) ? "&#9650; " + (p.kind === "leak" ? "leak" : p.kind === "fire" ? "smoke" : "trouble") : (p.kind === "sensor" || p.kind === "watch") ? "&#9650; " + p.kind : "", selN === p.pad);
    });
    $("graph").innerHTML = g;
  }

  var camOf = function (s, p) { return (s.cams || []).find(function (c) { return c.pad === p; }); };
  var camWord = function (c) { return !c ? "" : c.confirmed === "smoke" ? '<span class="word fire">SMOKE</span>' : c.smoke ? '<span class="word sensor">CHECKING</span>' : '<span class="word ok">CLEAR</span>'; };
  var ackOf = function (p) { return ACK[String(p)]; };

  function detail(s) {
    var h = "";
    if (SEL.t === "pad") {
      var p = s.pads.find(function (x) { return x.pad === SEL.pad; }), st = p.stats, n = st.reads || 1, ack = ackOf(p.pad), c = camOf(s, p.pad);
      var pa = Math.round(st.accepted / n * 100), pe = Math.round(st.escalated / n * 100);
      h += '<div class="t">pad ' + pad2(p.pad) + ' <span class="word ' + p.kind + '">' + (WORD[p.kind] || p.kind) + '</span></div><div class="hw">pico-pad' + pad2(p.pad) + " &#183; " + esc(hwOf(p)) + (c ? " &#183; camera cam-pad" + pad2(p.pad) : "") + "</div>";
      h += '<div class="msg ' + p.kind + '">' + esc(p.msg) + "</div>";
      h += '<div class="kv"><span>STATUS SINCE</span><b>' + (p.since || "-") + (ack ? " &#183; roger " + ack : "") + "</b></div>";
      h += '<div class="kv"><span>CASE RUNNING</span><b>' + (p.case ? CASEN[p.case] : "none, normal night") + "</b></div>";
      h += '<div class="kv"><span>PICO READS</span><b>' + st.reads.toLocaleString() + " &#183; " + (st.ms != null ? st.ms : "-") + " ms last read</b></div>";
      if (c) h += '<div class="kv"><span>CAMERA &rarr; NANO VISION</span><b>' + c.frames + " frames &#183; last answer " + (c.smoke ? "yes" : "no") + " (" + mg(c.margins[c.best]) + ")</b></div>";
      h += '<div class="kv last"><span>PICO SURE / PASSED TO NANO</span><b>' + pa + "% / " + pe + "%" + (st.overruled ? " &#183; " + st.overruled + " overruled" : "") + "</b></div>";
      h += '<div class="meter"><i class="m-pico"' + ST("width", pa + "%") + '></i><i class="m-nano"' + ST("width", pe + "%") + "></i></div>";
      h += '<div class="acts"><button type="button" class="btn sm pri"' + act("tab", "chat") + ">Ask Giga</button>" +
        '<button type="button" class="btn sm"' + act("scroll", "sens-title") + ">Sensors &darr;</button>" +
        (c ? '<button type="button" class="btn sm"' + act("sent", p.pad) + ">Camera: what was sent</button>" : "") +
        (p.kind !== "ok" && p.kind !== "starting" && !ack ? '<button type="button" class="btn sm"' + act("ack", p.pad) + ">roger</button>" : "") +
        caseButtons(p, c) + "</div>";
    } else if (SEL.t === "nano") {
      var rec = s.nano_recent || [], last = rec[0];
      h += '<div class="t">nano-gw <span class="word ok">ON AIR</span></div><div class="hw">Wave Nano 1.45B &#183; Jetson Orin class gateway (this recording: one lab GPU)</div>';
      h += '<div class="msg ok">Decides every reading a Pico is not sure about, from the evidence Pico attaches. It does not just copy Pico\'s guess. It receives text only; camera pictures go to nano-vision.</div>';
      h += '<div class="kv"><span>RECEIVES</span><b><span class="badge txt">TXT</span> evidence records from the 8 pads\' Picos, about ' + (last ? last.bytes : "-") + " bytes each</b></div>";
      h += '<div class="kv"><span>DECISIONS</span><b>' + s.nano_calls.toLocaleString() + " &#183; " + (s.nano_ms != null ? s.nano_ms : "-") + ' ms last</b></div><div class="kv"><span>BUILT</span><b>1.45B, trained from scratch by RogerAI</b></div>';
      if (last) h += '<div class="lastin">LAST TEXT IN &#183; FROM ' + esc(last.from) + " &#183; " + last.clock + '</div><pre class="rec">' + esc(last.record) + "</pre>";
      h += '<div class="scrollx" tabindex="0"><table class="mini"><thead><tr><th>AT</th><th>IN</th><th>PAD</th><th>SENSOR</th><th>PICO GUESSED</th><th>NANO SAID</th><th>P</th></tr></thead><tbody>' +
        rec.slice(0, 7).map(function (r) { return "<tr><td>" + r.clock + '</td><td><span class="badge txt">TXT</span></td><td>' + pad2(r.pad) + "</td><td>" + esc(r.sensor) + '</td><td class="muted">' + (LBL[r.child] || r.child) + '</td><td class="' + cls(r.nano) + '">' + (LBL[r.nano] || r.nano) + "</td><td>" + r.p + "</td></tr>"; }).join("") + "</tbody></table></div>";
    } else if (SEL.t === "vision" || SEL.t === "cam") {
      var vr = s.vision_recent || [], vf = (s.cams || []).some(function (c) { return c.confirmed === "smoke"; });
      h += '<div class="t">nano-vision <span class="word ' + (vf ? "fire" : "ok") + '">' + (vf ? "SMOKE" : "ON AIR") + '</span></div><div class="hw">Wave Nano-VL, fire module &#183; Jetson Orin class camera box (this recording: one RTX PRO 4500)</div>';
      h += '<div class="msg ' + (vf ? "fire" : "ok") + '">Reads every pad camera once a minute. Each frame goes in as 7 pictures, the whole view plus a 3&times;2 grid of crops, each with one question. It answers yes or no and how sure. Two yes frames in a row raise the call.</div>';
      h += '<div class="kv"><span>RECEIVES</span><b><span class="badge img">IMG</span> JPEG frames from ' + (s.cams || []).length + " cameras + one fixed question</b></div>";
      h += '<div class="kv"><span>ASKS</span><b>&ldquo;' + esc(s.question) + "&rdquo;</b></div>";
      h += '<div class="kv"><span>FRAMES READ</span><b>' + s.vision_calls + " frames &#183; " + s.vision_views + " pictures &#183; " + (s.vision_ms != null ? s.vision_ms : "-") + " ms per frame</b></div>";
      h += '<div class="scrollx" tabindex="0"><table class="mini"><thead><tr><th>AT</th><th>IN</th><th>CAMERA</th><th>SIZE</th><th>ANSWER</th><th class="num">MS</th></tr></thead><tbody>' +
        (vr.length ? vr.slice(0, 8).map(function (r) {
          return '<tr class="click"' + act("sent", r.pad) + "><td>" + r.clock + '</td><td><span class="badge img">IMG &times;' + r.views + "</span></td><td>cam-pad" + pad2(r.pad) + "</td><td>" + r.size[0] + "&times;" + r.size[1] + " &#183; " + (r.bytes / 1e6).toFixed(1) + ' MB</td><td class="' + (r.answer === "yes" ? "lab-drf" : "lab-ok") + '">' + r.answer + " " + mg(r.margin) + (r.where ? " &#183; " + esc(r.where.replace("the ", "").replace(" of the view", "")) : "") + '</td><td class="num">' + r.ms + "</td></tr>";
        }).join("") : '<tr><td colspan="6" class="muted">no frame read yet</td></tr>') + "</tbody></table></div>";
      h += '<div class="acts">' + (s.cams || []).map(function (c) { return '<button type="button" class="btn sm"' + act("sent", c.pad) + ">What cam-pad" + pad2(c.pad) + " sent</button>"; }).join("") +
        '<button type="button" class="btn sm"' + act("scroll", "cams") + ">Cameras &darr;</button></div>";
    } else {
      var gr = s.giga_recent || [];
      h += '<div class="t">giga-office <span class="word ok">ON AIR</span></div><div class="hw">Wave Giga 27B &#183; Q4_K_M, 16.5 GB &#183; sized for one RTX PRO 4500 in the field office (recorded on our lab\'s RTX PRO 6000)</div>';
      h += '<div class="msg ok">Answers the superintendent in plain words. It reads the verdicts from every pad, what the cameras saw and the site procedure, as text. Nothing leaves the field.</div>';
      h += '<div class="kv"><span>RECEIVES</span><b><span class="badge txt">TXT</span> site state + procedure + your question</b></div>';
      h += '<div class="kv"><span>ANSWERS RECORDED FOR THIS CASE</span><b>' + TAPE.chat.length + '</b></div><div class="kv"><span>BASE</span><b>fine-tune of an open Apache-2.0 model</b></div>';
      h += '<div class="scrollx" tabindex="0"><table class="mini"><thead><tr><th>AT</th><th>QUESTION</th><th class="num">TIME</th></tr></thead><tbody>' +
        (TAPE.chat.length ? TAPE.chat.map(function (r) { return '<tr class="click"' + act("chip", r.q) + "><td>" + r.clock + '</td><td class="wrapt">' + esc(r.q) + "</td><td>" + (r.ms / 1000).toFixed(1) + " s</td></tr>"; }).join("") : '<tr><td colspan="3" class="muted">no questions recorded</td></tr>') + "</tbody></table></div>";
      h += '<div class="acts"><button type="button" class="btn sm pri"' + act("tab", "chat") + '>Open chat</button><button type="button" class="btn sm"' + act("context") + '>What Giga read</button><button type="button" class="btn sm"' + act("sop") + ">Site procedure</button></div>";
    }
    $("detail").innerHTML = h;
  }

  var CAMSEEN = {};
  function cams(s) {
    var box = $("cams"), cs = s.cams || [];
    $("cam-title").textContent = cs.length ? "· " + cs.length + " cameras · " + s.vision_calls + " frames read" : "· starting";
    cs.forEach(function (c) {
      var el = root.querySelector("#ed-cam-" + c.pad);
      if (!el) {
        el = document.createElement("div"); el.className = "cam"; el.id = "ed-cam-" + c.pad;
        el.setAttribute("data-act", "pick"); el.setAttribute("data-arg", "cam:" + c.pad);
        el.tabIndex = 0; el.setAttribute("role", "button"); el.setAttribute("aria-label", "Camera on pad " + pad2(c.pad) + ": open in the detail card");
        el.innerHTML = '<div class="ct"><span>cam-pad' + pad2(c.pad) + " &#183; pad " + pad2(c.pad) + '</span><span class="w"></span></div><div class="cp">' + esc(c.place) + '</div>' +
          '<div class="feed"><img alt="The frame camera ' + pad2(c.pad) + ' sent" width="800" height="600" decoding="async"><div class="osd"><i></i><span class="o"></span></div><div class="tx">&rarr; nano-vision &#183; 7 pictures</div><div class="cells"></div></div><div class="body"></div><div class="acts"></div>';
        box.appendChild(el);
      }
      el.classList.toggle("fire", c.confirmed === "smoke");
      el.classList.toggle("selected", SEL.t === "cam" && SEL.pad === c.pad);
      el.querySelector(".w").innerHTML = camWord(c);
      var off = parseInt((c.file.split("_")[1] || "0"), 10);
      el.querySelector(".o").textContent = "cam-pad" + pad2(c.pad) + " · " + s.clock + " · frame " + c.frames + (c.mode === "smoke" && off >= 0 ? " · fire +" + Math.round(off / 60) + " min" : "");
      var key = TAPE.id + ":" + c.frames + ":" + c.img;
      if (CAMSEEN[c.pad] !== key) {
        var fresh = !CAMSEEN[c.pad]; CAMSEEN[c.pad] = key;
        el.querySelector("img").src = img(c);
        if (!fresh) { var tx = el.querySelector(".tx"); tx.classList.remove("go"); void tx.offsetWidth; tx.classList.add("go"); }
        var W = c.size[0], H = c.size[1];
        el.querySelector(".cells").innerHTML = c.boxes.slice(1).map(function (b, k) {
          var m = c.margins[k + 1], hit = c.smoke && c.best === k + 1;
          return '<div class="cell' + (hit ? " hit" : "") + '" style="left:' + (b[0] / W * 100) + "%;top:" + (b[1] / H * 100) + "%;width:" + ((b[2] - b[0]) / W * 100) + "%;height:" + ((b[3] - b[1]) / H * 100) + '%"><span>' + (m > 2 ? "yes" : "no") + " " + mg(m) + "</span></div>";
        }).join("");
      }
      el.querySelector(".body").innerHTML = '<div class="ck"><span>SENT</span><b><span class="badge img">IMG</span> 7 pictures &#183; ' + (c.bytes / 1e6).toFixed(1) + " MB &#183; " + c.ms + ' ms</b></div><div class="ck"><span>ASKED</span><b>' + esc(s.question) +
        '</b></div><div class="ck"><span>ANSWER</span><b class="' + (c.smoke ? "lab-drf" : "lab-ok") + '">' + (c.smoke ? "yes, " + esc(c.where) : "no") + " &#183; " + mg(c.margins[c.best]) + " &#183; whole view " + mg(c.margins[0]) +
        '</b></div><div class="ck"><span>LAST ' + Math.max(2, c.series.length) + " FRAMES</span><b>" + spark(c.series, c.confirmed === "smoke" ? "var(--ed-red)" : "var(--ed-vis)", -8, 9) + "</b></div>";
      var t = tapeFor("smoke", c.pad);
      el.querySelector(".acts").innerHTML = '<button type="button" class="btn sm"' + act("sent", c.pad) + ">exactly what was sent</button>" +
        (c.mode === "smoke" ? '<button type="button" class="btn sm"' + act("tape", "normal") + ">1 &middot; reset</button>" : t ? '<button type="button" class="btn sm red"' + act("tape", t.id) + ">5 &middot; replay a fire</button>" : "");
    });
  }

  function showSent(pad) {
    var s = state(), c = camOf(s, pad); if (!c) return;
    var N = ["whole view"].concat(s.tile_names), W = c.size[0], H = c.size[1], url = img(c);
    var h = '<div class="mono small muted">EXACTLY WHAT CAM-PAD' + pad2(pad) + " SENT TO NANO VISION &#183; frame " + c.frames + " &#183; " + esc(c.file) + " &#183; " + W + "&times;" + H + "</div>";
    h += '<p class="gap">7 pictures, each sent with the same question: <b>&ldquo;' + esc(s.question) + '&rdquo;</b> The answer is read as how much more likely &ldquo;yes&rdquo; is than &ldquo;no&rdquo; (above +2 counts as smoke).</p>';
    h += '<div class="views">' + c.margins.map(function (m, k) {
      var b = c.boxes[k], bw = b[2] - b[0], bh = b[3] - b[1];
      var style = "aspect-ratio:" + bw + "/" + bh + ";background-image:url(" + url + ");background-size:" + (W / bw * 100) + "% " + (H / bh * 100) + "%;background-position:" +
        (W === bw ? 0 : b[0] / (W - bw) * 100) + "% " + (H === bh ? 0 : b[1] / (H - bh) * 100) + "%";
      return '<figure class="' + (k === 0 ? "full" : "") + (c.smoke && c.best === k ? " hit" : "") + '"><div class="crop" role="img" aria-label="' + esc(N[k]) + '" style="' + style + '"></div><figcaption>' + esc(N[k]) + ' &#183; answer <span class="' + (m > 2 ? "lab-drf" : "lab-ok") + '">' + (m > 2 ? "yes" : "no") + " " + mg(m) + "</span></figcaption></figure>";
    }).join("") + "</div>";
    h += '<div class="mono small muted">Raw answer for the whole view, top tokens: ' + c.raw.map(function (t) { return esc(JSON.stringify(t[0])) + " " + t[1]; }).join(" &#183; ") + "</div>";
    h += '<div class="mono small muted gap">Shown here cut from an 800 px copy of the frame; the model received each picture cut from the full ' + W + "&times;" + H + " frame. A public wildfire camera, not an oil and gas site; the data credit is under the console.</div>";
    dialog(h, true);
  }

  function render() {
    var fk = focusKey();
    draw();
    refocus(fk);
  }
  function draw() {
    var s = state();
    $("clock").textContent = s.clock; graph(s); detail(s); cams(s); pos();
    $("s-read").innerHTML = fmtB(s.bytes_read); $("s-sent").innerHTML = fmtB(s.bytes_sent);
    $("s-pico").innerHTML = s.reads.toLocaleString() + " <small>" + (s.pi_ms != null ? s.pi_ms : "-") + " ms cpu</small>";
    $("s-nano").innerHTML = s.nano_calls.toLocaleString() + " <small>" + (s.nano_ms != null ? s.nano_ms : "-") + " ms</small>";
    $("s-vis").innerHTML = s.vision_calls.toLocaleString() + " <small>" + (s.vision_ms != null ? s.vision_ms : "-") + " ms</small>";
    $("s-giga").innerHTML = TAPE.chat.length + " <small>recorded</small>";
    var tr = s.pads.filter(function (p) { return p.kind !== "ok" && p.kind !== "starting"; });
    $("s-calls").innerHTML = tr.length + (tr.some(function (p) { return hot(p.kind); }) ? ' <small class="lab-drf">&#9650; hi</small>' : "");
    $("andon").innerHTML = s.pads.map(function (p) {
      var call = p.kind === "ok" || p.kind === "starting" ? "all sensors read normal" : "&#9650; " + esc(p.msg.split(".")[0].toLowerCase());
      var cam = camOf(s, p.pad);
      return '<button type="button" class="tile ' + p.kind + (SEL.t === "pad" && SEL.pad === p.pad ? " selected" : "") + '"' + act("pick", "pad:" + p.pad) + '><span class="u">pad ' + pad2(p.pad) + "<small>" + (p.since || "") + '</small></span><span class="w">' + (WORD[p.kind] || p.kind) + '</span><span class="c">' + call + '</span><span class="hw">' + (p.pad === 7 ? "pico on cpu &#183; raspberry pi" : "pico &#183; computer, prometheus") + (cam ? " &#183; camera" : "") + " &#183; " + p.stats.reads + " reads</span></button>";
    }).join("");
    var n = function (k) { return s.pads.filter(function (p) { return p.kind === k; }).length; };
    $("rack").innerHTML = "<b>THE FIELD</b> " + s.pads.length + " pads &nbsp; " + n("ok") + " on air &nbsp; " + (n("machine") + n("leak") + n("fire")) + " trouble &nbsp; " + (n("sensor") + n("watch")) + " sensor";
    $("sens-title").textContent = "· pad " + pad2(VPAD) + (VPAD === 7 ? " · Raspberry Pi, Pico on CPU" : "");
    $("padseg").innerHTML = s.pads.map(function (p) { return '<button type="button" class="' + (p.pad === VPAD ? "on " : "") + (p.kind !== "ok" && p.kind !== "starting" ? "k-" + p.kind : "") + '"' + act("pick", "pad:" + p.pad) + ">" + pad2(p.pad) + "</button>"; }).join("");
    $("sensors").innerHTML = s.live.length ? s.live.map(function (r, i) {
      var pv = r.pico ? (r.pico.accepted ? '<span class="' + cls(r.pico.verdict) + '">' + LBL[r.pico.verdict] + "</span>" : '<span class="lab-uns">unsure &rarr; nano</span>') : "&hellip;";
      var nv = r.nano ? '<span class="' + cls(r.nano.verdict) + '">' + (LBL[r.nano.verdict] || r.nano.verdict) + '</span> <span class="muted">' + r.nano.p + "</span>" : '<span class="muted">-</span>';
      var f = r.confirmed || r.final, dig = r.unit === "%" || r.unit === "mm/s" ? 2 : 1;
      var sc = f === "drifting" ? "var(--ed-red)" : f && f !== "none" && f !== "unsure" ? "var(--ed-amber)" : "var(--ed-blue)";
      return "<tr><td>" + esc(r.name) + '</td><td class="num">' + r.series[r.series.length - 1].toFixed(dig) + ' <span class="muted">' + esc(r.unit) + "</span></td><td>" + spark(r.series, sc) + '</td><td class="num ' + (Math.abs(r.slope || 0) > 0.3 ? "lab-drf" : "muted") + '">' + (r.slope == null ? "" : (r.slope > 0 ? "+" : "") + r.slope.toFixed(2)) +
        '</td><td class="clk"' + act("show", i) + ">" + pv + '</td><td class="clk"' + act("show", i) + ">" + nv + "</td><td>" + (r.check ? '<span class="lab-flt clk"' + act("show", i) + ">overruled</span>" : '<span class="muted">ok</span>') + '</td><td class="' + cls(f) + '">' + (f ? LBL[f] : "&hellip;") + "</td></tr>";
    }).join("") : '<tr class="empty"><td colspan="8">The recording reaches pad ' + pad2(VPAD) + "'s sensor detail in a few seconds.</td></tr>";
    $("fleethead").innerHTML = "<tr><th>PAD</th><th>STATUS</th>" + s.channels.map(function (c) { return '<th class="num">' + c[0].toUpperCase() + '<br><span class="unit">' + c[1] + "</span></th>"; }).join("") + "</tr>";
    $("fleet").innerHTML = s.fleet.map(function (r) {
      var p = s.pads.find(function (x) { return x.pad === r.pad; });
      return '<tr class="click' + (r.pad === VPAD ? " rowsel" : "") + '"' + act("pick", "pad:" + r.pad) + "><td>pad " + pad2(r.pad) + '</td><td class="k-' + p.kind + '">' + (WORD[p.kind] || "").toLowerCase() + "</td>" +
        r.ch.map(function (c, ci) { return '<td class="num ' + cls(c.label) + '">' + (c.last == null ? "&hellip;" : c.last.toFixed(s.channels[ci][1] === "%" || s.channels[ci][1] === "mm/s" ? 2 : 1)) + "</td>"; }).join("") + "</tr>";
    }).join("");
    var WHY = {
      fire: ["smoke near a pad can be a fire at the compressor or a wildfire moving toward it", "call 911, then the superintendent (procedure step 6); nobody drives in alone"],
      machine: ["a compressor running hot and shaking can fail within days, and a failure stops the pad", "send a technician today; check the oil level and the cooler fan first (procedure step 3)"],
      leak: ["gas is leaving the line between the two meters: lost product, and a safety risk", "call the area foreman (procedure step 5); check for a work order before anyone drives out"],
      sensor: ["a bad sensor hides the real reading; the machine itself is fine", "no trip tonight; replace the sensor on the next visit (procedure steps 1 and 2)"],
      watch: ["one sensor drifting alone is usually the sensor", "keep watching; it becomes a call if a second sensor moves with it"]
    };
    var PR = function (k) { return k === "fire" ? 2 : hot(k) ? 1 : 0; };
    tr.sort(function (a, b) { return PR(b.kind) - PR(a.kind); });
    $("trouble-head").textContent = (tr.length ? tr.length + " standing. " : "") + "Standing calls, priority first. Roger acknowledges.";
    $("trouble").innerHTML = tr.length ? tr.map(function (p) {
      var ack = ackOf(p.pad), pri = hot(p.kind) ? "&#9650; HI" : "&#9650; MED", w = WHY[p.kind] || ["", ""];
      return '<tr class="has-why click"' + act("pick", "pad:" + p.pad) + '><td class="' + (hot(p.kind) ? "lab-drf" : "lab-flt") + '">' + pri + "</td><td>" + (p.since || "-") + "</td><td>pad " + pad2(p.pad) + '</td><td class="wrapt">' + esc(p.msg.split(".")[0].toLowerCase()) + "</td><td>" +
        (hot(p.kind) ? (p.kind === "leak" ? "call foreman" : p.kind === "fire" ? "call 911" : "send a person") : "no trip") + "</td><td>" + (ack ? "roger, " + ack : "-") + "</td><td>" +
        (ack ? "" : '<button type="button" class="btn sm"' + act("ack", p.pad) + ">roger</button>") + '</td></tr><tr class="why"><td colspan="7"><span class="why"><b>WHY IT MATTERS</b>' + w[0] + " &nbsp;<b>DO</b>" + w[1] + "</span></td></tr>";
    }).join("") : '<tr class="empty"><td colspan="7">All clear.</td></tr>';
    $("events").innerHTML = s.log.length ? s.log.map(function (l) {
      return '<tr class="click"' + act("pick", "pad:" + l.pad) + "><td>" + l.clock + "</td><td>pad " + pad2(l.pad) + '</td><td class="wrapt k-' + l.kind + '">' + esc(l.text.replace(/^Pad \d+: /, "")) + '</td><td class="num">' + l.bytes + "</td></tr>";
    }).join("") : '<tr class="empty"><td colspan="4">Nothing has happened on this Edge yet.</td></tr>';
  }

  /* ---- dialogs, chat, actions ----------------------------------------------------------- */
  function dialog(h, wide) {
    var d = $("dlg"); $("dlgbody").innerHTML = h; d.classList.toggle("wide", !!wide);
    if (d.showModal) d.showModal(); else d.setAttribute("open", "");
  }
  function show(i) {
    var s = state(), r = s.live[i]; if (!r || !r.pico) return;
    var h = '<div class="mono small muted">pad ' + pad2(VPAD) + " &#183; " + esc(r.name) + " &#183; " + esc(r.tag) + '</div><p class="gap">What Pico read (made on ' + (VPAD === 7 ? "the Pi" : "the pad\'s computer") + ' from the last 96 readings):</p><pre>' + (r.frame ? esc(r.frame) : "The exact input is in the recording for this case's own pad, pad " + pad2(TAPE.pad) + ".") + "</pre><p>Pico: best guess <b>" + (LBL[r.pico.best] || r.pico.best) + "</b> (p " + r.pico.p + "). " +
      (r.pico.accepted ? "Its check is sure, so it answers." : "Its check is not sure (could be: " + r.pico.set.map(function (x) { return LBL[x] || x; }).join(", ") + "), so it passes the reading up to Nano.") + "</p>";
    if (r.nano) h += (r.nano.record ? '<p class="gap">What Nano read:</p><pre>' + esc(r.nano.record) + "</pre>" : "") + "<p>Nano: <b>" + (LBL[r.nano.verdict] || r.nano.verdict) + "</b> (p " + r.nano.p + ")</p>";
    if (r.check) h += '<p class="amber">Gateway check against the raw numbers: ' + esc(r.check) + ". Counted as healthy.</p>";
    dialog(h);
  }
  function toast(t) { var e = $("toast"); e.textContent = t; e.classList.add("on"); clearTimeout(e._t); e._t = setTimeout(function () { e.classList.remove("on"); }, 2400); }
  function tab(t) {
    root.querySelectorAll(".tab[data-t]").forEach(function (x) { var on = x.getAttribute("data-t") === t; x.classList.toggle("on", on); x.setAttribute("aria-selected", on ? "true" : "false"); });
    $("edge").hidden = t !== "edge"; $("chat").hidden = t !== "chat";
    if (t === "chat") chips();
    if (root.scrollIntoView) root.scrollIntoView({ block: "start", behavior: "smooth" });
  }
  function clearChat() {
    CHAT = [];
    $("thread").innerHTML = '<div class="hero" id="ed-hero"><div class="w">((&middot;))</div><p class="h">Ask the field.</p><p>Every answer came from the state of all 8 pads and the site procedure, on the site\'s own server. Pick a question below.</p></div>';
    chips();
  }
  function chips() {
    var asked = {}; CHAT.forEach(function (q) { asked[q] = 1; });
    var bad = state().pads.some(function (p) { return p.kind !== "ok" && p.kind !== "starting"; });
    $("chips").innerHTML = TAPE.chat.filter(function (r) { return !asked[r.q]; }).map(function (r, i) {
      return '<button type="button" class="chip' + (i > 1 && bad && i < 4 ? " hot" : "") + '"' + act("chip", r.q) + ">" + esc(r.q) + "</button>";
    }).join("");
  }
  function send(q) {
    var r = TAPE.chat.find(function (x) { return x.q === q; }); if (!r || CHAT.indexOf(q) >= 0) return;
    var hero = root.querySelector("#ed-hero"); if (hero) hero.remove();
    CHAT.push(q);
    var th = $("thread");
    th.insertAdjacentHTML("beforeend", '<div class="q">' + esc(q) + "</div>");
    var a = document.createElement("div"); a.className = "a"; a.innerHTML = '<span class="muted">reading the field&hellip;</span>'; th.appendChild(a);
    chips();
    setTimeout(function () {
      a.innerHTML = esc(r.answer) + '<span class="meta">recorded from <b>wave-giga-27b</b> on our lab machine &#183; ' + (r.ms / 1000).toFixed(1) + " s &#183; " + (r.tokens != null ? r.tokens : "-") + " tokens &#183; read the " + r.clock + " state of 8 pads &#183; nothing metered</span>";
      a.scrollIntoView({ block: "nearest" });
    }, Math.min(1400, r.ms || 600));
  }
  function pick(arg) {
    var m = String(arg).split(":");
    SEL = m[1] ? { t: m[0], pad: +m[1] } : { t: m[0] };
    if (SEL.t === "pad" || SEL.t === "cam") VPAD = SEL.pad;
    HOLD = 0; render();
  }
  function onKey(e) {
    if (!TAPE) return;   // not until the recording has loaded
    if (/^(INPUT|TEXTAREA|SELECT)$/.test(e.target.tagName) || $("dlg").open || e.altKey || e.ctrlKey || e.metaKey) return;
    var r = root.getBoundingClientRect(); if (r.bottom < 0 || r.top > innerHeight) return;
    var k = KEYCASE[e.key]; if (!k) return;
    var t = tapeFor(k, VPAD);
    if (t) { setTape(t.id); return; }
    toast(k === "smoke" && !camOf(state(), VPAD) ? "pad " + pad2(VPAD) + " has no camera; cameras are on pads 4, 7 and 9" : CASEN[k] + " on pad " + pad2(VPAD) + " was not recorded; on a live call, any pad");
  }

  root.addEventListener("click", function (e) {
    var el = e.target.closest("[data-act]"); if (!el || !root.contains(el)) return;
    var a = el.getAttribute("data-act"), arg = el.getAttribute("data-arg");
    if (el.tagName === "A") return;
    e.stopPropagation();
    if (a === "pick") pick(arg);
    else if (a === "tape") setTape(arg);
    else if (a === "tab") tab(arg);
    else if (a === "sent") showSent(+arg);
    else if (a === "show") show(+arg);
    else if (a === "ack") { ACK[String(arg)] = state().clock; toast("roger, pad " + pad2(+arg)); render(); }
    else if (a === "chip") { if ($("chat").hidden) tab("chat"); send(arg); }
    else if (a === "context") dialog('<div class="mono small muted">EXACTLY WHAT WAVE GIGA READ, AT THE END OF THIS CASE</div><pre>' + esc(TAPE.context) + "</pre>");
    else if (a === "sop") dialog('<div class="mono small muted">SITE PROCEDURE (SAMPLE, WRITTEN FOR THIS DEMO)</div><pre>' + esc(REC.sop) + "</pre>");
    else if (a === "close") { var dl = $("dlg"); if (dl.close) dl.close(); else dl.removeAttribute("open"); }
    else if (a === "clearchat") clearChat();
    else if (a === "scroll") { var t = $(arg); if (t) t.scrollIntoView({ behavior: "smooth", block: "start" }); }
    else if (a === "restart") { ACK = {}; seek(0); PLAY = true; render(); }
    else if (a === "playpause") { if (I >= TAPE.frames.length - 1) { ACK = {}; seek(0); PLAY = true; render(); } else { PLAY = !PLAY; pos(); } }
  });
  root.addEventListener("keydown", function (e) {
    if ((e.key === "Enter" || e.key === " ") && e.target.matches(".cam[data-act]")) { e.preventDefault(); e.target.click(); }
  });
  document.addEventListener("keydown", onKey);

  fetch(SRC, { credentials: "omit" }).then(function (r) { if (!r.ok) throw new Error(r.status); return r.json(); }).then(function (rec) {
    REC = rec;
    skeleton();
    root.classList.add("is-ready");
    setTape("normal", true);
    timer = setInterval(step, 1000);
  }).catch(function () {
    root.innerHTML = '<p class="ed-load">The recording did not load. Reload the page, or <a data-lets-talk="demo" aria-expanded="false" href="mailto:labs@rogerai.fm?subject=Live%20demo%20on%20real%20hardware">book a live demo</a>.</p>';
  });
})();
