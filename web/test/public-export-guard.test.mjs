// The public repo is this tree without the broker (.public-export leaves out
// cmd/rogerai-broker). A web test that reads a broker file fails there with ENOENT unless it
// is marked with needsBroker (test/_html.mjs), which skips it when the broker source is
// absent. This is the web twin of structural.PrivateSourceAbsent for the Go tests.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync, existsSync } from "node:fs";
import path from "node:path";
import { WEB, BROKER_DIR, needsBroker } from "./_html.mjs";

const TESTS = path.join(WEB, "test");
const code = (f) => readFileSync(path.join(TESTS, f), "utf8")
  .replace(/\/\*[\s\S]*?\*\//g, "")
  .replace(/^\s*\/\/.*$/gm, "")
  .replace(/\s\/\/ .*$/gm, "");
// a broker path in code: a "cmd/rogerai-broker/..." literal or the "cmd", "rogerai-broker" pair
const READS_BROKER = /["'`]cmd\/rogerai-broker\/|["']cmd["'],\s*["']rogerai-broker["']/;

test("every web test file that reads broker source marks those tests with needsBroker", () => {
  const files = readdirSync(TESTS).filter((f) => f.endsWith(".test.mjs") && f !== "public-export-guard.test.mjs");
  const readers = files.filter((f) => READS_BROKER.test(code(f)));
  assert.ok(readers.length >= 2, `found the files that read broker source (${readers})`);
  for (const f of readers) {
    const c = code(f);
    assert.match(c, /import \{[^}]*\bneedsBroker\b[^}]*\} from "\.\/_html\.mjs"/, `${f} imports needsBroker`);
    assert.match(c, /\btest\([^\n]*, needsBroker, /, `${f} marks at least one test with needsBroker`);
  }
});

test("needsBroker skips only when the broker source is absent", () => {
  // in the private tree nothing is skipped; in the public export the marked tests are
  assert.equal("skip" in needsBroker, !existsSync(BROKER_DIR));
  if (existsSync(BROKER_DIR)) assert.deepEqual(needsBroker, {});
  else assert.match(needsBroker.skip, /public export/);
});
