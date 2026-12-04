// console-edge-inspect.js - what the EDGE tab's inspector adds so it shows what the terminal's
// machine and device pages show (features/edge/console_parity.feature). It reads only what
// GET /api/edge already sent and returns plain data: the page draws every value as text.
(function (root) {
  "use strict";

  // rows are the extra lines for the selected node n: [{ k, v, cls, copy }].
  function rows(d, n) {
    var out = [];
    var facts = d.facts, selfID = d.self_status && d.self_status.node_id;
    // This machine: the facts the terminal's machine page shows, in the server's words. It is
    // known by its node id; only a server that sent none falls back to the name.
    if (facts && (selfID ? n.id === selfID : n.name && n.name === d.self)) {
      if (facts.machine) out.push({ k: "this machine", v: facts.machine });
      (facts.authority || []).forEach(function (line, i) { out.push({ k: i ? "" : "authority", v: line }); });
      if (facts.discovery) out.push({ k: "discovery", v: facts.discovery });
      if (facts.enroll_against) out.push({ k: "add a device", v: facts.enroll_against, copy: true });
    }
    // Who said yes to a capability that needed a yes.
    (n.caps || []).forEach(function (c) {
      if (c.confirmed_by) out.push({ k: c.name, v: "confirmed by " + c.confirmed_by });
    });
    // What the Edge expects of this device and did not find.
    (d.drift || []).forEach(function (x) {
      // a drift row carries its device's id; only a row without one is matched by name
      if (x.node_id ? x.node_id !== n.id : x.node !== n.name) return;
      if (x.unknown) out.push({ k: "drift", v: "expected " + x.expected + ", not reported", cls: "muted" });
      else out.push({ k: "drift", v: "expected " + x.expected + ", found " + x.found, cls: "edge-alert" });
    });
    return out;
  }

  // offline are the agents kept on this Edge whose roger is not running: [{ name, on }]. The rule
  // is the terminal's: an agent runs when a roger of its name runs on this machine. What a member
  // last reported does not count.
  function offline(d) {
    var mine = d.self_instances || [], nodes = d.nodes || [];
    var out = [];
    (d.persistent_agents || []).forEach(function (a) {
      if (mine.some(function (i) { return i.name === a.name; })) return;
      var on = "";
      nodes.forEach(function (n) { if (n.id === a.node) on = n.name; });
      out.push({ name: a.name, on: on });
    });
    return out;
  }

  var api = { rows: rows, offline: offline };
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  } else {
    root.RogerConsoleEdgeInspect = api;
  }
})(this);
