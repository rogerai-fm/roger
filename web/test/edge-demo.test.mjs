// Field demo (research-edge-demo.html, 2026-11-29): the edge console playing a recorded live run.
// Pins (a) the recording: every camera frame it names ships, none over the image weight cap;
// (b) the outward-copy rules of the model pages (model-pages.test.mjs BANNED) on everything the
// page and its script show, with the camera source named only in the data credit, in the form the
// vision module's licence asks for; (c) the console plays every tape to its end with no error.
import { test, before } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync, existsSync, statSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { JSDOM } from "jsdom";

const WEB = path.join(path.dirname(fileURLToPath(import.meta.url)), "..");
const SRC = path.join(WEB, "src");
const DIST = path.join(WEB, "dist");
const REC = JSON.parse(readFileSync(path.join(SRC, "data", "edge-demo-replay.json"), "utf8"));
const SCRIPT = readFileSync(path.join(SRC, "js", "edge-demo.js"), "utf8");

before(() => execFileSync("node", ["build.mjs"], { cwd: WEB }));

test("(a) every camera frame the recording names ships, each under 300 KB", () => {
  const bad = [];
  for (const t of REC.tapes) for (const f of t.frames) for (const c of f.cams || []) {
    const p = path.join(SRC, "assets", "edge-demo", "cam", c.img + ".webp");
    if (!existsSync(p)) bad.push(`${t.id}: missing ${c.img}`);
    else if (statSync(p).size > 300 * 1024) bad.push(`${t.id}: ${c.img} over 300 KB`);
  }
  assert.deepEqual([...new Set(bad)], []);
});

test("(a) every tape starts whole and every chat answer has its question", () => {
  for (const t of REC.tapes) {
    for (const k of ["clock", "pads", "fleet", "channels", "cams", "log"]) assert.ok(k in t.frames[0], `${t.id}: frame 0 has ${k}`);
    for (const qa of t.chat) assert.ok(qa.q && qa.answer && qa.clock, `${t.id}: a whole question and answer`);
  }
});

const BANNED = [
  [/hugging\s?face/i, "Hugging Face"],
  // a claim of being first (the console's own "priority first", "newest first" are ordering, not claims)
  [/\b(the|our|world'?s|industry'?s) first\b|\b(novel|unprecedented)\b|state[- ]of[- ]the[- ]art/i, "a first / novel / state of the art claim"],
  [/Gulnaz|Galieva|Miguel|Quijada|\bLuis\b/i, "a founder's name"],
  [/localhost|127\.0\.0\.1|systemd|\.service\b|\/mnt\/|~\/|hermes|workstation|computer-scientist|RogGentoo|rogerai-internal/i, "a host, path or service name"],
  [/FIgLib|HPWREN|pyro-?sdis|PyroNear|SKAB|ALERTCalifornia|SigLIP|Idefics|SmolLM/i, "a dataset or component name"],
  [/\bcorpus\b|billion tokens|(?<![\d.])90B\b|\btokens of\b|dataset/i, "a data source or training detail"],
  [/\bv\d+[a-z]\b|\bR\.\d+/, "a build or run id"],
  [/\bClaude\b|AI assistant|revenue/i, "an assistant credit or revenue claim"],
];
const CREDIT_RE = /<p class="ed-credit"[^>]*>[\s\S]*?<\/p>/;

test("(b) the page and its console keep the outward-copy rules; the source is named only in its credit", () => {
  const html = readFileSync(path.join(DIST, "research-edge-demo.html"), "utf8");
  const main = html.slice(html.indexOf("<main"), html.indexOf("</main>")).replace(/<!--[\s\S]*?-->/g, "");
  const credit = main.match(CREDIT_RE);
  assert.ok(credit, "the data credit block is on the page");
  for (const w of ["Data courtesy of HPWREN, University of California San Diego", "Commercial Use Permission", "not intended for decision-making"])
    assert.ok(credit[0].replace(/\s+/g, " ").includes(w), `the credit says: ${w}`);
  // the script, comments left out (its code and its words)
  const strings = SCRIPT.replace(/\/\*[\s\S]*?\*\//g, "").replace(/^\s*\/\/.*$/gm, "");
  const shown = REC.tapes.map((t) => t.title + " " + t.chat.map((qa) => qa.q + " " + qa.answer).join(" ") + " " + t.context).join(" ") + " " + REC.sop;
  for (const [where, text] of [["page", main.replace(CREDIT_RE, " ")], ["script", strings], ["recording", shown]])
    for (const [re, what] of BANNED) assert.doesNotMatch(text, re, `${where}: ${what}`);
  assert.doesNotMatch(main + strings + shown, /[–—]/, "no en or em dash");
});

test("(c) the console plays every tape to its end with no error", async () => {
  const html = readFileSync(path.join(DIST, "research-edge-demo.html"), "utf8");
  const dom = new JSDOM(html, { url: "http://localhost/research-edge-demo.html", pretendToBeVisual: true, runScripts: "outside-only" });
  const w = dom.window, errors = [];
  w.addEventListener("error", (e) => errors.push(String(e.message)));
  let tick = null;
  w.setInterval = (fn) => { tick = fn; return 1; };
  w.fetch = async () => ({ ok: true, json: async () => JSON.parse(JSON.stringify(REC)) });
  w.HTMLElement.prototype.scrollIntoView = function () {};
  try { w.eval(SCRIPT); } catch (e) { errors.push(String(e)); }
  for (let i = 0; i < 20 && !tick; i++) await new Promise((r) => setTimeout(r, 5));
  assert.ok(tick, "the console started its clock");
  const root = w.document.querySelector("[data-edge-demo]");
  const click = (sel) => { const el = root.querySelector(sel); assert.ok(el, sel); el.dispatchEvent(new w.MouseEvent("click", { bubbles: true })); };
  for (const t of REC.tapes) {
    click(`.tapebtn[data-tape="${t.id}"]`);
    for (let i = 0; i < t.frames.length + 2; i++) tick();
    assert.match(root.querySelector("#ed-pos").textContent, /end of the recording/, `${t.id} reaches its end`);
    assert.equal(root.querySelector("#ed-clock").textContent, t.frames.reduce((c, f) => f.clock || c, ""), `${t.id}: the clock shows the last frame`);
    for (const sel of ['[data-act="pick"][data-arg="nano"]', '[data-act="pick"][data-arg="vision"]', '[data-act="pick"][data-arg="giga"]', `[data-act="pick"][data-arg="pad:${t.pad}"]`]) click(sel);
    click('[data-act="sent"]'); click('[data-act="close"]');
    click('.tab[data-t="chat"]');
    for (const qa of t.chat) { click(`.chip[data-arg="${qa.q.replace(/"/g, '\\"')}"]`); }
    assert.equal(root.querySelectorAll("#ed-thread .q").length, t.chat.length, `${t.id}: each question asked once`);
    click('.tab[data-t="edge"]');
  }
  assert.deepEqual(errors, []);
});

test("(c) a key before the recording loads does nothing; a focused control keeps focus through playback", async () => {
  const html = readFileSync(path.join(DIST, "research-edge-demo.html"), "utf8");
  const dom = new JSDOM(html, { url: "http://localhost/research-edge-demo.html", pretendToBeVisual: true, runScripts: "outside-only" });
  const w = dom.window, errors = [];
  w.addEventListener("error", (e) => errors.push(String(e.message)));
  let tick = null, release;
  w.setInterval = (fn) => { tick = fn; return 1; };
  const gate = new Promise((r) => { release = r; });
  w.fetch = async () => { await gate; return { ok: true, json: async () => JSON.parse(JSON.stringify(REC)) }; };
  w.HTMLElement.prototype.scrollIntoView = function () {};
  w.eval(SCRIPT);
  w.document.dispatchEvent(new w.KeyboardEvent("keydown", { key: "3", bubbles: true }));
  assert.deepEqual(errors, [], "a key while loading throws nothing");
  release();
  for (let i = 0; i < 20 && !tick; i++) await new Promise((r) => setTimeout(r, 5));
  const root = w.document.querySelector("[data-edge-demo]");
  root.querySelector('.tapebtn[data-tape="machine"]').dispatchEvent(new w.MouseEvent("click", { bubbles: true }));
  const tile = () => root.querySelector('#ed-andon [data-arg="pad:4"]');
  tile().focus();
  const t = REC.tapes.find((x) => x.id === "machine");
  for (let i = 0; i < t.frames.length + 2; i++) tick();
  assert.equal(w.document.activeElement, tile(), "focus stays on the pad 4 tile through every redraw");
  assert.equal(root.querySelector("#ed-clock").textContent, t.frames.reduce((c, f) => f.clock || c, ""), "the console still reaches its last frame");
  assert.match(tile().textContent, /TROUBLE/, "and draws it: pad 4 shows its call");
  assert.deepEqual(errors, []);
});
