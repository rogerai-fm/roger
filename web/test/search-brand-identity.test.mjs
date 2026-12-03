// Executable behavior lock for features/web/search_brand_identity.feature (the web rules;
// the broker robots rule is locked by cmd/rogerai-broker/robots_test.go).
import { test, before } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { createHash } from "node:crypto";
import path from "node:path";
import { WEB, DIST, SRC } from "./_html.mjs";
import { decodeHTML } from "entities";

const read = (p) => readFileSync(path.join(DIST, p), "utf8");
before(() => execFileSync("node", ["build.mjs"], { cwd: WEB }));

const sitemapPages = () =>
  [...read("sitemap.xml").matchAll(/<loc>https:\/\/rogerai\.fm\/([^<]*)<\/loc>/g)].map((m) => m[1] || "index.html");
const ldBlocks = (html) =>
  [...html.matchAll(/<script[^>]*application\/ld\+json[^>]*>([\s\S]*?)<\/script>/g)].map((m) => JSON.parse(m[1]));
const nodes = (html) => ldBlocks(html).flatMap((b) => b["@graph"] || [b]);
const text = (html) => decodeHTML(html.replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ").trim();
const NOINDEX = ["dashboard", "console", "keys", "account", "private", "confidential", "why"];
// every page that carries the shared head: the indexable set plus the noindex set
const allPages = () => [...sitemapPages(), ...NOINDEX.map((p) => `${p}.html`)];
const EM_DASH = String.fromCharCode(0x2014);
const names = (n) => [].concat(n.alternateName || []);
const pngSize = (file) => {
  const b = readFileSync(file);
  assert.equal(b.toString("ascii", 1, 4), "PNG", `${file} is a PNG`);
  return [b.readUInt32BE(16), b.readUInt32BE(20)];
};

/* ---- Rule: structured data names every spelling of the brand ---- */

test("Organization lists the two-word spelling and the domain on every page", () => {
  const pages = allPages();
  assert.ok(pages.length >= 47, `pages found (${pages.length})`);
  for (const p of pages) {
    const orgs = nodes(read(p)).filter((n) => n["@id"] === "https://rogerai.fm/#org" && n["@type"]);
    assert.equal(orgs.length, 1, `${p}: exactly one node with the #org id`);
    const org = orgs[0];
    assert.equal(org.name, "RogerAI", `${p}: name`);
    for (const alt of ["Roger AI", "rogerai.fm", "RogerAI.fm"]) {
      assert.ok(names(org).includes(alt), `${p}: Organization alternateName contains "${alt}"`);
    }
  }
});

test("WebSite lists the same alternate name", () => {
  const site = nodes(read("index.html")).find((n) => n["@type"] === "WebSite");
  assert.ok(site, "a WebSite node");
  assert.equal(site.name, "RogerAI");
  assert.ok(names(site).includes("Roger AI"), 'WebSite alternateName contains "Roger AI"');
});

test("alternate names never include another company's name or a product we do not ship", () => {
  for (const p of allPages()) {
    for (const n of nodes(read(p))) {
      for (const alt of names(n)) {
        assert.doesNotMatch(alt, /\.(?:ai|net|com|io|xyz)\b|minecraft|Wave (?:Micro|Nano|Core)/i, `${p}: alternateName "${alt}"`);
      }
    }
  }
});

test("the existing Organization values are unchanged", () => {
  const org = nodes(read("index.html")).find((n) => n["@id"] === "https://rogerai.fm/#org" && n["@type"]);
  assert.equal(org.legalName, "RogerAI, Inc.");
  assert.equal(org.logo, "https://rogerai.fm/og-home.png");
  assert.deepEqual(org.subOrganization, { "@id": "https://rogerai.fm/#labs" });
  assert.deepEqual(org.sameAs, [
    "https://apps.apple.com/us/app/rogerai-fm/id6785743752",
    "https://github.com/rogerai-fm",
    "https://x.com/RogerAI_fm",
    "https://huggingface.co/rogerai-fyi",
  ]);
});

test("the iOS app keeps its own alternate names", () => {
  const app = nodes(read("app.html")).find((n) => n["@type"] === "SoftwareApplication");
  assert.deepEqual(app.alternateName, ["RogerAI.fm App", "RogerAI.fyi"]);
});

/* ---- Rule: the two-word spelling appears in visible copy ---- */

const visibleText = (file) =>
  text(read(file).replace(/<head>[\s\S]*?<\/head>/, "").replace(/<script[\s\S]*?<\/script>/g, ""));
const HOME_LEAD =
  "RogerAI (Roger AI) is an AI company in Orange County, California. We design decentralized networks " +
  "and the marketplace on them, and we pretrain our own models from scratch for machines and " +
  "manufacturing. Our cloud is global. Our footprint is local.";
const COMPANY_SENTENCE = "RogerAI (Roger AI) is based in Orange County, California.";
const FAQ_OPENING = "RogerAI (Roger AI) is an AI company in Orange County, California.";

test('the homepage lead under "What RogerAI is." starts with the spelling and is otherwise unchanged', () => {
  const html = read("index.html");
  const lead = html.match(/<h2[^>]*>What RogerAI is\.<\/h2>[\s\S]*?<p[^>]*>([\s\S]*?)<\/p>/)?.[1] || "";
  assert.equal(text(lead), HOME_LEAD);
});

test("the Company page states the spelling in one sentence with the name and the place", () => {
  assert.ok(visibleText("company.html").includes(COMPANY_SENTENCE), `visible text carries "${COMPANY_SENTENCE}"`);
});

test('FAQ: the "What is RogerAI?" answer starts with the spelling, visible and in the FAQPage data', () => {
  const { declared, visible } = faq();
  assert.ok((declared.get("What is RogerAI?") || "").startsWith(FAQ_OPENING), "FAQPage answer");
  assert.ok((visible.get("What is RogerAI?") || "").startsWith(FAQ_OPENING), "visible answer");
});

test("no page introduces the spelling another way", () => {
  for (const p of allPages()) {
    const html = read(p);
    const all = [visibleText(p), ...[...html.matchAll(/content="([^"]*)"/g)].map((m) => decodeHTML(m[1])),
      ...ldBlocks(html).map((b) => JSON.stringify(b))].join(" ");
    assert.doesNotMatch(all, /(?:sometimes|also)\s+(?:written|spelled|called)\s+Roger AI/i, p);
  }
});

const companySentence = () => COMPANY_SENTENCE;

const faq = () => {
  const html = read("faq.html");
  const block = ldBlocks(html).find((b) => b["@type"] === "FAQPage");
  const declared = new Map(block.mainEntity.map((q) => [q.name, q.acceptedAnswer.text]));
  const visible = new Map();
  const parts = html.split(/<h3 class="faq__q"[^>]*>/).slice(1);
  for (const part of parts) {
    const [q, rest] = part.split(/<\/h3>/);
    visible.set(text(q), text((rest || "").split(/<h[23][ >]|<\/section>/)[0]));
  }
  return { declared, visible };
};

for (const q of ["What is RogerAI?", "Who makes RogerAI?", "Is RogerAI the same as other products called Roger AI?"]) {
  test(`FAQ: "${q}" is visible and in the FAQPage data with the same answer`, () => {
    const { declared, visible } = faq();
    assert.ok(visible.has(q), "visible question");
    assert.ok(declared.has(q), "FAQPage question");
    assert.ok(visible.get(q).includes(declared.get(q)), "the visible answer carries the structured answer text");
  });
}

test('FAQ: "Who makes RogerAI?" names the company, the place and the team background, and no person or employer', () => {
  const a = faq().declared.get("Who makes RogerAI?") || "";
  assert.match(a, /RogerAI, Inc\., a Delaware corporation/);
  assert.match(a, /Orange County, California/);
  assert.match(a, /engineering team has years of experience in high-tech manufacturing and industrial machine learning/);
  // the only name is RogerAI's own: no person, no other organization, nothing about a past or present job
  assert.doesNotMatch(a, /\b(?:formerly|previously|former|worked|works|employ\w*)\b|\bex-/i);
  const proper = a.match(/\b[A-Z][A-Za-z]+\b/g).filter((w) =>
    !["RogerAI", "Inc", "Delaware", "Our", "Orange", "County", "California"].includes(w));
  assert.deepEqual(proper, [], "no other proper name appears");
});

test("FAQ: the shared-name answer points at rogerai.fm, claims no affiliation, and names no other company", () => {
  const a = faq().declared.get("Is RogerAI the same as other products called Roger AI?") || "";
  assert.match(a, /rogerai\.fm/);
  assert.match(a, /not affiliated/i);
  // no other company: the only domain is ours, and the only names are RogerAI and the shared "Roger AI"
  const domains = (a.match(/\b[\w-]+\.[a-z]{2,}\b/gi) || []).filter((d) => d !== "rogerai.fm");
  assert.deepEqual(domains, [], "no domain but rogerai.fm");
  const proper = a.match(/\b[A-Z][A-Za-z]+\b/g).filter((w) =>
    !["No", "Several", "Roger", "AI", "RogerAI", "Orange", "County", "California"].includes(w));
  assert.deepEqual(proper, [], "no other proper name appears");
});

test("the new homepage, FAQ and Company copy follows house style", () => {
  const { declared } = faq();
  for (const q of ["What is RogerAI?", "Who makes RogerAI?", "Is RogerAI the same as other products called Roger AI?"]) {
    const a = declared.get(q) || "";
    assert.ok(a.length > 0, `${q} has an answer`);
    assert.ok(!a.includes(EM_DASH), "no em dash");
    assert.doesNotMatch(a, /\d/, "no figure of any kind");
  }
  for (const c of [companySentence(), HOME_LEAD]) {
    assert.ok(!c.includes(EM_DASH), "no em dash");
    assert.doesNotMatch(c, /\d/, "no figure of any kind");
  }
});

test("the homepage title is unchanged and the description carries the spelling", () => {
  const page = read("index.html");
  assert.match(page, /<title>RogerAI - local AI models and inference infrastructure<\/title>/);
  const desc = page.match(/<meta name="description" content="([^"]+)"/)?.[1] || "";
  assert.equal(
    decodeHTML(desc),
    "RogerAI (Roger AI) is an American AI research and infrastructure company building open models for constrained hardware alongside an OpenAI-compatible network.",
  );
  assert.ok(decodeHTML(desc).length <= 160, "no longer than 160 characters");
  const social = "American AI research on open models for constrained hardware, and one OpenAI-compatible local endpoint.";
  assert.equal(decodeHTML(page.match(/<meta property="og:description" content="([^"]+)"/)?.[1] || ""), social);
  assert.equal(decodeHTML(page.match(/<meta name="twitter:description" content="([^"]+)"/)?.[1] || ""), social);
});

/* ---- Rule: crawlers get the icon files they request ---- */

test("/favicon.ico exists and holds at least a 48x48 image", () => {
  const file = path.join(DIST, "favicon.ico");
  assert.ok(existsSync(file), "favicon.ico is in the built site");
  const b = readFileSync(file);
  assert.deepEqual([b.readUInt16LE(0), b.readUInt16LE(2)], [0, 1], "ICO header");
  const sizes = Array.from({ length: b.readUInt16LE(4) }, (_, i) => b[6 + i * 16] || 256);
  assert.ok(sizes.some((s) => s >= 48), `an image of 48px or more (found ${sizes})`);
});

test("every page declares the SVG icon, a 48px-multiple PNG icon and a 180px PNG touch icon", () => {
  for (const p of allPages()) {
    const html = read(p);
    assert.match(html, /<link rel="icon" href="favicon\.svg" type="image\/svg\+xml" \/>/, `${p}: SVG icon kept`);
    const png = html.match(/<link rel="icon" type="image\/png" sizes="(\d+)x(\d+)" href="([^"]+\.png)" \/>/);
    assert.ok(png, `${p}: a PNG icon link`);
    const side = Number(png[1]);
    assert.ok(side === Number(png[2]) && side % 48 === 0, `${p}: PNG icon side is a multiple of 48 (${side})`);
    assert.deepEqual(pngSize(path.join(DIST, png[3])), [side, side], `${p}: ${png[3]} is the declared size`);
    const touch = html.match(/<link rel="apple-touch-icon" href="([^"]+)" \/>/);
    assert.ok(touch && /\.png$/.test(touch[1]), `${p}: apple-touch-icon is a PNG`);
    assert.deepEqual(pngSize(path.join(DIST, touch[1])), [180, 180], `${p}: touch icon is 180x180`);
  }
});

test("each raster icon is pinned to favicon.svg by a source hash", () => {
  const want = createHash("sha256").update(readFileSync(path.join(SRC, "favicon.svg"))).digest("hex");
  const html = read("index.html");
  const icons = [
    "favicon.ico",
    html.match(/<link rel="icon" type="image\/png"[^>]*href="([^"]+)"/)?.[1],
    html.match(/<link rel="apple-touch-icon" href="([^"]+\.png)"/)?.[1],
  ];
  for (const icon of icons) {
    assert.ok(icon, "icon is declared");
    const pin = path.join(SRC, `${icon}.source-sha256`);
    assert.ok(existsSync(pin), `${icon}.source-sha256 exists`);
    assert.equal(readFileSync(pin, "utf8").trim().split(/\s+/)[0], want, `${icon} was rendered from the current favicon.svg`);
  }
});

/* ---- Rule: the site's robots file and the noindex set are unchanged ---- */

test("robots.txt still allows all paths and declares the sitemap", () => {
  const robots = read("robots.txt");
  assert.match(robots, /^User-agent: \*\nAllow: \/$/m);
  assert.match(robots, /^Sitemap: https:\/\/rogerai\.fm\/sitemap\.xml$/m);
  assert.doesNotMatch(robots, /^Disallow:/m);
});

test("account pages and the retired Why page stay noindex and out of the sitemap", () => {
  const sitemap = read("sitemap.xml");
  for (const p of NOINDEX) {
    assert.match(read(`${p}.html`), /<meta name="robots" content="noindex" ?\/>/, `${p}.html is noindex`);
    assert.ok(!sitemap.includes(`/${p}.html<`), `${p}.html is not in the sitemap`);
  }
});
