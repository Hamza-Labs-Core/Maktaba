// Epic 62 story 62.01 (ts): the trusted keys for screens, actions and data, and the
// screen@1 checks, as Go's pluginmanifest and pluginscreen tests check them.
import { strict as assert } from "node:assert";
import { existsSync, readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

import { CODES, ManifestInvalid, checkScreen, hostOpKnown, validate } from "../src/manifest.js";

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, "..", "..", "..", "..", "..");
const corpus = join(root, "shared", "plugins", "testdata", "manifests");
const files = (p: string) => {
  const f = join(corpus, "package", p);
  return existsSync(f) ? readFileSync(f) : undefined;
};
const VALID = readFileSync(join(corpus, "valid", "trusted_screens.toml"), "utf8");

function codes(src: string, trusted = true): Set<string> {
  try {
    validate(src, files, { trusted });
  } catch (e) {
    if (e instanceof ManifestInvalid) return new Set(e.errors.map((x) => x.code));
    throw e;
  }
  return new Set();
}

test("the trusted keys normalise with their defaults", () => {
  const m = validate(VALID, files, { trusted: true }) as Record<string, any>;
  assert.deepEqual(
    m.trusted.screen.map((s: Record<string, unknown>) => s.db),
    ["any", "postgres", "any"],
  );
  assert.equal(m.trusted.data[0].batch, 5000);
  assert.equal(m.trusted.data[1].batch, 2000n);
});

test("a third party's trusted keys are refused naming trusted.screen", () => {
  const src = readFileSync(join(corpus, "invalid", "trusted_screen_untrusted.toml"), "utf8");
  assert.throws(
    () => validate(src, files),
    (e: unknown) =>
      e instanceof ManifestInvalid &&
      e.errors.length === 1 &&
      e.errors[0]?.code === CODES.trustedField &&
      e.errors[0]?.path === "trusted/screen",
  );
});

test("a built-in manifest is read with its trusted keys only when trusted", () => {
  assert.ok(codes(VALID, false).has(CODES.trustedField));
  assert.ok(codes(VALID.replace('"tv.maktaba.review"', '"dev.example.review"')).has(CODES.reservedId));
  assert.equal(hostOpKnown("review.nothing"), false);
});

test("trusted refusals", () => {
  for (const [old, now, code] of [
    ['undo = "flags.reopen"', 'undo = "flags.nothing"', CODES.badAction],
    ['statement = "review.flags_skip"', 'statement = "review.flags_nothing"', CODES.badAction],
    ['confirm = "confirm.resolve"', 'confirm = "confirm.nothing"', CODES.missingString],
    ['id = "studio"', 'id = "queue"', CODES.badScreen],
    ['path = "/review/studio/:videoId"', 'path = "/review/studio"', CODES.badScreen],
    ["catchup = { word_check", "catchup = { other", CODES.invalid],
    ['"review.fix_catchup_libraries"', '"review.flags_skip"', CODES.invalid],
    ['tables = ["word_flags"]', 'tables = ["word_flags", "eval_runs"]', CODES.badData],
    ['group_key = "eval_sets.id"', "", CODES.badData],
    ['delete = ["review.data_word_flags_delete"]', 'delete = ["review.flags_skip"]', CODES.badData],
    ['"review.data_eval_runs_delete", ', "", CODES.badData],
    ['what = "data.eval_sets.what"', 'what = "data.nothing"', CODES.missingString],
  ] as const) {
    const src = VALID.replace(old, now);
    assert.notEqual(src, VALID, old);
    assert.ok(codes(src).has(code), `${old}: want ${code}, got ${[...codes(src)]}`);
  }
});

test("a data delete takes the range form only (story 62.05)", () => {
  assert.equal(codes(VALID).size, 0);
  const name = "queries/review.data_word_flags_delete.sql";
  const header = (files(name) as Buffer).toString("utf8").split("\n").slice(0, 4).join("\n");
  // the IN form plans a full scan on Postgres 17
  const inForm = `${header}\nDELETE FROM word_flags WHERE id IN (\n  SELECT id FROM word_flags WHERE id > $2 ORDER BY id LIMIT $1)\nRETURNING id\n`;
  const swapped = (p: string) => (p === name ? Buffer.from(inForm) : files(p));
  let got = new Set<string>();
  try {
    validate(VALID, swapped, { trusted: true });
  } catch (e) {
    if (!(e instanceof ManifestInvalid)) throw e;
    got = new Set(e.errors.map((x) => x.code));
  }
  assert.ok(got.has(CODES.badData), `want ${CODES.badData}, got ${[...got]}`);
});

const ctx = {
  actions: new Set(["a.list", "a.run", "a.clip"]),
  screens: new Set(["home"]),
  params: new Set(["videoId"]),
};
const doc = (...blocks: string[]) =>
  `{"screen":1,"title":"t.title","layout":"list","sources":{"s":{"action":"a.list"}},"blocks":[${blocks.join(",")}]}`;
const QUEUE = '{"type":"queue","id":"q","source":"s","primary":"$row.text"}';
const LINE = '{"type":"transcript_line","id":"line","text":"$sel.q.text"}';
const run = (arg: string, key = "", id = "act") =>
  `{"type":"actions","id":"${id}","buttons":[{"label":"b","action":"a.run","args":{"x":"${arg}"}${key ? `,"key":"${key}"` : ""}}]}`;

test("changed spans only of a transcript_line", () => {
  const ok = checkScreen(doc(QUEUE, LINE, run("$sel.line.changed")), ctx);
  assert.deepEqual(ok.errors, []);
  assert.ok(ok.keys.includes("t.title"));
  const bad = checkScreen(doc(QUEUE, run("$sel.q.changed")), ctx);
  assert.deepEqual(
    bad.errors.map((e) => e.code),
    [CODES.badScreen],
  );
});

test("screen refusals", () => {
  for (const raw of [
    doc(run("$param.setId")),
    doc(run("$filter.status")),
    doc(QUEUE, run("$checked.q")),
    doc(QUEUE, run("$value.q")),
    doc(run("$row.a.b.c.d")),
    doc(QUEUE, run("$row.a", "KeyJ")),
    doc(run("$row.a", "KeyU")),
    doc(run("a".repeat(201))),
    doc(run("a\\u0007b")),
    doc(run("a".repeat(70000))),
    doc('{"type":"notice","id":"n","text":"n","html":"x"}'),
    doc('{"type":"word_picker","id":"wp","for":"q","candidates":"$sel.q.c"}', QUEUE),
    doc('{"type":"clip_player","id":"cp","clip":{"action":"a.clip"},"nudge_ms":0.5}'),
    '{"screen":1,',
  ]) {
    const r = checkScreen(raw, ctx);
    assert.ok(r.errors.length > 0 && r.errors.every((e) => e.code === CODES.badScreen), raw.slice(0, 200));
  }
  const fine = checkScreen(doc(QUEUE, run("$5 a month", "KeyA"), run("ب".repeat(200), "", "b2")), ctx);
  assert.deepEqual(fine.errors, []);
});
