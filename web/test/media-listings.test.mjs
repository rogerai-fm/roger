// Second review B (2026-12-13, docs/media-api.md SB10): image and video offers ride /discover and
// /market beside chat (slice 5), priced per image or per second. No page that lists models for
// chat may show them as chat models, as vision chat, or priced per token. Each page keeps an
// allow-list, isListable: chat, the older "text", none (an older broker), and on the pages that
// already show voice in its own roles, tts and stt. Run: node --test web/test/media-listings.test.mjs
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import path from "node:path";

const dir = path.dirname(fileURLToPath(import.meta.url));
const read = (f) => readFileSync(path.join(dir, "../src/js", f), "utf8");

// isListable is one line in each file, so it can be run here exactly as the page runs it.
function listable(file) {
  const m = read(file).match(/function isListable\(o\) \{.*\}\n/);
  assert.ok(m, `${file} has no isListable allow-list`);
  return new Function(`${m[0]}; return isListable;`)();
}

for (const [file, voice] of [["playbox.js", true], ["market.js", true], ["bands.js", true], ["calc.js", false]]) {
  test(`${file}: only chat${voice ? " and voice" : ""} offers are listed, never image or video`, () => {
    const ok = listable(file);
    for (const m of [undefined, "", "chat", "text", "CHAT"]) assert.equal(ok({ model: "x", modality: m }), true, String(m));
    for (const m of ["image", "video", "search", "embeddings", "something-new"]) assert.equal(ok({ model: "x", modality: m }), false, m);
    for (const m of ["tts", "stt"]) assert.equal(ok({ model: "x", modality: m }), voice, m);
  });
}

test("each listing reads its offers through the allow-list", () => {
  const uses = {
    "playbox.js": ["function bandsFromOffers", "function oneJobModels"],
    "market.js": ["function aggregate", "function fromMarket"],
    "bands.js": ["function fromMarket", "function fromDiscover"],
    "calc.js": ["fetch(BROKER + \"/market\""],
  };
  for (const [file, fns] of Object.entries(uses)) {
    const src = read(file);
    for (const fn of fns) {
      const at = src.indexOf(fn);
      assert.ok(at >= 0, `${file}: ${fn} not found`);
      assert.match(src.slice(at, at + 1200), /isListable\(/, `${file}: ${fn} does not use isListable`);
    }
  }
});

test("market.js: an image offer of a chat model's name never joins its channel or prices it", () => {
  const src = read("market.js");
  const mod = { exports: {} };
  new Function("module", "window", src)(mod, undefined);
  const chat = { model: "m", modality: "chat", online: true, price_out: 2, tps: 30 };
  const image = { model: "m", modality: "image", online: true, price_out: 40000 };
  const video = { model: "v", modality: "video", online: true, price_out: 50000 };
  const ch = mod.exports.aggregate([chat, image, video]);
  assert.deepEqual(ch.map((c) => c.model), ["m"]);
  assert.equal(ch[0].providers, 1);
});
