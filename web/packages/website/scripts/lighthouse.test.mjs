// Story 60.04: which URLs each Lighthouse run measures (scripts/lighthouse.mjs).
// Run: node --test web/packages/website/scripts/lighthouse.test.mjs
import assert from "node:assert/strict";
import test from "node:test";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";
import zlib from "node:zlib";
import {
  atRatio,
  config,
  familiesChanged,
  handMadePattern,
  handMadeUrls,
  measure,
  noisePng,
  pick,
  RUNTIME_RETRIES,
  runtimeErrorOf,
  sample,
  verdict,
} from "./lighthouse.mjs";

const pages = [
  { url: "/install/nas/", family: "install" },
  { url: "/install/qnap/", family: "install" },
  { url: "/ar/install/nas/", family: "install" },
  { url: "/ar/install/qnap/", family: "install" },
  { url: "/problems/x/", family: "problems" },
  { url: "/ar/problems/x/", family: "problems" },
];
const reps = { install: ["/install/nas/"], problems: [] };
const hand = ["/", "/ar/", "/404", "/ar/404"];

test("the hand-made pages: their paths, the 404 at /404 (status 200, which Lighthouse measures)", () => {
  // the front door, the 404 and the legal pages (60.07); the install chooser (60.05) is the
  // download page's guides now, and /install/ redirects there
  const all = [
    ...hand,
    // a TV's QR page (58.03): it forwards only with a code, so it is measured as it stands
    "/tv/",
    "/ar/tv/",
    ...["privacy", "terms"].flatMap((n) => [`/legal/${n}/`, `/ar/legal/${n}/`]),
    // the problem index (60.06), a family's own page
    "/problems/",
    "/ar/problems/",
    // the download page (60.11), a family of one page
    "/download/",
    "/ar/download/",
    // the help index (60.12)
    "/help/",
    "/ar/help/",
  ];
  assert.deepEqual(handMadeUrls(), all);
  const re = new RegExp(handMadePattern());
  for (const u of all) assert.ok(re.test(`http://127.0.0.1:8787${u}`), u);
  assert.ok(!re.test("http://127.0.0.1:8787/install/nas/"));
  // the config the runs use carries the pattern, never the placeholder
  assert.ok(!JSON.stringify(config()).includes("HAND_MADE"));
});

test("a pull request: the hand-made pages and the representatives in both languages, 3 runs", () => {
  const r = pick({ set: "pr", pages, reps, hand });
  assert.deepEqual(r.repeated, [
    "/",
    "/404",
    "/ar/",
    "/ar/404",
    "/ar/install/nas/",
    "/install/nas/",
  ]);
  assert.deepEqual(r.single, []);
});

test("a change to a family's generator or source runs the whole family, one run per page", () => {
  assert.deepEqual(familiesChanged(["web/packages/install/site/install/qnap/index.html"]), [
    "install",
  ]);
  assert.deepEqual(familiesChanged(["web/vite.install.config.ts"]), ["install"]);
  assert.deepEqual(familiesChanged(["shared/api/problems.json"]), ["problems"]);
  assert.deepEqual(familiesChanged(["web/src/help/content/en/a.md"]), ["help"]);
  // the shell renders the problem and help pages too, and wraps the install guides
  for (const f of [
    "web/packages/website/scripts/shell.mjs",
    "web/packages/website/design/shell.css",
    "web/packages/website/src/shell-head.js",
  ])
    assert.deepEqual(familiesChanged([f]), ["help", "install", "problems"], f);
  // part B's shell draws the problem and help pages (Epic 60 Phase 3), not the install guides
  for (const f of ["web/packages/website/design/site.css", "web/packages/website/src/part-b.css"])
    assert.deepEqual(familiesChanged([f]), ["help", "problems"], f);
  assert.deepEqual(familiesChanged(["README.md", "web/packages/installer.ts"]), []);
  const r = pick({ set: "pr", pages, reps, hand, changed: ["web/packages/install/src/page.ts"] });
  assert.deepEqual(r.single, ["/ar/install/qnap/", "/install/qnap/"]);
  assert.ok(!r.single.some((u) => r.repeated.includes(u)), "no URL twice");
});

test("the deploy adds the pages the last nightly failed, measured 3 times", () => {
  const r = pick({ set: "pr", pages, reps, hand, extra: ["/install/qnap/"] });
  assert.ok(r.repeated.includes("/install/qnap/"));
});

test("the nightly sweep: every page once, split into shards that cover it exactly", () => {
  const all = pick({ set: "all", pages, reps, hand }).single;
  assert.equal(all.length, hand.length + pages.length);
  const shards = [1, 2, 3].map(
    (i) => pick({ set: "all", pages, reps, hand, shard: [i, 3] }).single
  );
  assert.deepEqual(shards.flat().sort(), [...all].sort());
  for (const s of shards) assert.ok(s.length >= 3 && s.length <= 4);
});

test("the nightly's verdict: each shard's failures, and every page of a shard with no result", (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "verdict-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const put = (i, v) => {
    fs.mkdirSync(path.join(dir, `shard-${i}`), { recursive: true });
    fs.writeFileSync(path.join(dir, `shard-${i}`, "failures.json"), v);
  };
  put(1, "[]");
  put(2, '["/install/qnap/"]');
  put(3, "{not json");
  const urls = { 3: ["/ar/", "/x/"], 4: ["/y/"] };
  const v = verdict({ shards: 4, dir, shardUrls: (i) => urls[i] ?? [] });
  assert.deepEqual(v.failed, ["/ar/", "/install/qnap/", "/x/", "/y/"]);
  assert.equal(v.notes.length, 2);
  put(3, "[]");
  put(4, "[]");
  put(2, "[]");
  assert.deepEqual(verdict({ shards: 4, dir, shardUrls: () => ["/z/"] }).failed, []);
});

test("a large changed family is sampled evenly, both languages; a small one runs whole", () => {
  const big = Array.from({ length: 288 }, (_, i) => `/problems/p${String(i).padStart(3, "0")}/`);
  const urls = [...big, ...big.map((u) => `/ar${u}`)];
  const s = sample(urls, 16);
  assert.equal(s.length, 16);
  assert.ok(s.includes("/problems/p000/") && s.includes("/problems/p287/"), "first and last");
  for (const u of s.filter((u) => !u.startsWith("/ar/"))) assert.ok(s.includes(`/ar${u}`), u);
  assert.deepEqual(sample(["/b/", "/a/"], 16), ["/a/", "/b/"]);
  const fam = urls.map((url) => ({ url, family: "problems" }));
  const r = pick({
    set: "pr",
    pages: fam,
    reps: { problems: [] },
    hand,
    changed: ["shared/api/problems.json"],
  });
  assert.equal(r.single.length, 16);
  // the nightly still sweeps every page
  assert.equal(pick({ set: "all", pages: fam, reps: {}, hand }).single.length, hand.length + 576);
});

// ---- a run Lighthouse could not finish is measured again; a low score is not ---------------

const lhr = (url, extra = {}) =>
  JSON.stringify({
    requestedUrl: `http://127.0.0.1:8787${url}`,
    categories: { performance: { score: 1 } },
    audits: {},
    ...extra,
  });

/** A fake lhci collect: each call answers the next scripted result and writes its lhrs. */
function fakeCollect(work, script) {
  const calls = [];
  let n = 0;
  const run = async (args) => {
    calls.push(args);
    const step = script[Math.min(n++, script.length - 1)];
    const dir = path.join(work, ".lighthouseci");
    if (!args.includes("--additive")) fs.rmSync(dir, { recursive: true, force: true });
    fs.mkdirSync(dir, { recursive: true });
    for (const [url, extra] of step.write ?? [])
      fs.writeFileSync(path.join(dir, `lhr-${n}-${Math.random()}.json`), lhr(url, extra));
    return { status: step.status, out: step.out ?? "" };
  };
  return { run, calls };
}

const NAVSTART =
  "Runtime error encountered: Something went wrong with recording the trace over your page load. Please run Lighthouse again. (NO_NAVSTART)";

function tmpWork(t) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "lh-retry-"));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  return { work: path.join(dir, "work"), log: path.join(dir, "lhci.log") };
}

test("runtimeErrorOf: the code of a run Lighthouse could not finish, else null", () => {
  assert.equal(runtimeErrorOf(NAVSTART), "NO_NAVSTART");
  assert.equal(runtimeErrorOf('{"runtimeError": {\n "code": "NO_FCP", "message": "x"}}'), "NO_FCP");
  assert.equal(runtimeErrorOf("Error: connect ECONNREFUSED 127.0.0.1:8787"), null);
  assert.equal(runtimeErrorOf("Assertion failed: categories:performance 0.81 < 0.95"), null);
});

test("a run Lighthouse could not finish is measured again, only the unmeasured URLs, logged", async (t) => {
  const { work, log } = tmpWork(t);
  const urls = ["/a/", "/b/", "/c/"];
  const { run, calls } = fakeCollect(work, [
    // /a/ measured 3 times; /b/ stopped after 1 run on NO_NAVSTART; /c/ never reached
    { status: 1, out: NAVSTART, write: [["/a/"], ["/a/"], ["/a/"], ["/b/"]] },
    { status: 0, write: [["/b/"], ["/b/"], ["/b/"], ["/c/"], ["/c/"], ["/c/"]] },
  ]);
  const said = [];
  await measure({
    base: "http://127.0.0.1:8787",
    urls,
    runs: 3,
    work,
    rcFile: "rc",
    chrome: "c",
    log,
    run,
    say: (l) => said.push(l),
  });
  assert.equal(calls.length, 2);
  const retried = calls[1].filter((a) => a.startsWith("--url=")).map((a) => a.slice(27));
  assert.deepEqual(retried, ["/b/", "/c/"]);
  assert.ok(calls[1].includes("--additive"), "the retry keeps /a/'s runs");
  assert.match(said[0], /NO_NAVSTART.*2 unmeasured URL\(s\).*retry 1 of 2/);
  assert.match(fs.readFileSync(log, "utf8"), /retry 1 of 2/);
  // /b/'s partial run was dropped: every URL ends with exactly 3 runs
  const lhrs = fs.readdirSync(path.join(work, ".lighthouseci"));
  assert.equal(lhrs.length, 9);
});

test("a kept lhr with a runtimeError is measured again too", async (t) => {
  const { work, log } = tmpWork(t);
  const { run, calls } = fakeCollect(work, [
    { status: 0, write: [["/a/"], ["/a/", { runtimeError: { code: "NO_FCP" } }], ["/a/"]] },
    { status: 0, write: [["/a/"], ["/a/"], ["/a/"]] },
  ]);
  await measure({
    base: "http://127.0.0.1:8787",
    urls: ["/a/"],
    runs: 3,
    work,
    rcFile: "rc",
    chrome: "c",
    log,
    run,
    say: () => {},
  });
  assert.equal(calls.length, 2);
  assert.equal(fs.readdirSync(path.join(work, ".lighthouseci")).length, 3);
});

test("Lighthouse failing three times in a row fails the run, after two retries", async (t) => {
  const { work, log } = tmpWork(t);
  const { run, calls } = fakeCollect(work, [{ status: 1, out: NAVSTART, write: [] }]);
  await assert.rejects(
    measure({
      base: "http://x",
      urls: ["/a/"],
      runs: 3,
      work,
      rcFile: "rc",
      chrome: "c",
      log,
      run,
      say: () => {},
    }),
    /NO_NAVSTART after 3 attempts/
  );
  assert.equal(calls.length, 1 + RUNTIME_RETRIES);
});

test("a collect that failed for another reason is not retried", async (t) => {
  const { work, log } = tmpWork(t);
  const { run, calls } = fakeCollect(work, [
    { status: 1, out: "Error: connect ECONNREFUSED", write: [] },
  ]);
  await assert.rejects(
    measure({
      base: "http://x",
      urls: ["/a/"],
      runs: 3,
      work,
      rcFile: "rc",
      chrome: "c",
      log,
      run,
      say: () => {},
    }),
    /lhci collect failed \(1\)/
  );
  assert.equal(calls.length, 1);
});

test("a low score is a measurement: collected once, never retried", async (t) => {
  const { work, log } = tmpWork(t);
  const low = { categories: { performance: { score: 0.41 } } };
  const { run, calls } = fakeCollect(work, [
    {
      status: 0,
      write: [
        ["/a/", low],
        ["/a/", low],
        ["/a/", low],
      ],
    },
  ]);
  await measure({
    base: "http://x",
    urls: ["/a/"],
    runs: 3,
    work,
    rcFile: "rc",
    chrome: "c",
    log,
    run,
    say: () => {},
  });
  assert.equal(calls.length, 1, "no second collect for a score under the bar");
  assert.equal(fs.readdirSync(path.join(work, ".lighthouseci")).length, 3);
});

// ---- the image-delivery bar (the home page's screenshots) --------------------------------------

const { getAllAssertionResults } = createRequire(import.meta.url)("@lhci/utils/src/assertions.js");

/** A run of the home page as lhci reads it: `listed` images in image-delivery-insight, and the
 * FCP and TTI lhci picks its median run by. */
function homeRun(listed, fcp) {
  const url = "http://127.0.0.1:8787/";
  const score = (s) => ({ score: s });
  return {
    requestedUrl: url,
    finalUrl: url,
    finalDisplayedUrl: url,
    categories: {
      performance: score(0.98),
      accessibility: score(1),
      "best-practices": score(1),
      seo: score(1),
    },
    audits: {
      "first-contentful-paint": { numericValue: fcp },
      interactive: { numericValue: fcp + 500 },
      "cumulative-layout-shift": { numericValue: 0 },
      "total-byte-weight": { numericValue: 280000 },
      "image-delivery-insight": {
        score: listed ? 0 : 1,
        details: {
          type: "table",
          items: Array.from({ length: listed }, (_, i) => ({ url: `${url}shots/${i}.avif` })),
        },
      },
    },
  };
}

const imageDelivery = (rc, runs) =>
  getAllAssertionResults(rc.ci.assert, runs).filter((a) => a.auditId === "image-delivery-insight");

test("image delivery: one run that lost the emulated DPR (all 5 listed) does not fail the page", () => {
  // CI runs 46392081649 and 46388899105: one of the three runs listed every screenshot at its CSS
  // size, and lhci's median run (by FCP and TTI) was that run. The middle FCP is the bad run.
  const runs = [homeRun(0, 1000), homeRun(5, 1100), homeRun(0, 1200)];
  assert.deepEqual(imageDelivery(config(), runs), []);
  // the bar as it was, on the median run, fails these same runs
  const old = config();
  for (const m of old.ci.assert.assertMatrix)
    if (m.assertions["image-delivery-insight"])
      m.assertions["image-delivery-insight"][1].aggregationMethod = "median-run";
  assert.equal(imageDelivery(old, runs).length, 1);
});

test("image delivery: an image listed in most runs, or in a single run, still fails", () => {
  for (const listed of [[1, 1, 1], [5, 5, 0], [0, 2, 2], [1]]) {
    const runs = listed.map((n, i) => homeRun(n, 1000 + i * 100));
    const failed = imageDelivery(config(), runs);
    assert.equal(failed.length, 1, `listed ${listed}`);
    assert.equal(failed[0].level, "error");
  }
});

/** A run of the Arabic home page whose image-delivery-insight lists one image: a `file` px wide
 * and high, in a CSS box `box`, `bytes` long, named as displayed at `shown`. */
function listing({ file, box, shown = box, bytes, srcset = true }) {
  const run = homeRun(1, 1000);
  run.configSettings = { screenEmulation: { deviceScaleFactor: 1.75 } };
  run.audits["image-delivery-insight"].details.items = [
    {
      node: {
        path: srcset ? "1,HTML,1,BODY,0,PICTURE,2,IMG" : "1,HTML,1,BODY,0,IMG",
        snippet: srcset ? '<img src="a.avif" srcset="a.avif 1200w">' : '<img src="a.avif">',
        boundingRect: { width: box[0], height: box[1] },
      },
      url: "http://127.0.0.1:8787/a.avif",
      totalBytes: bytes,
      subItems: {
        items: [
          {
            reason: `This image file is larger than it needs to be (${file.join("x")}) for its displayed dimensions (${shown.join("x")}). Use responsive images to reduce the image download size.`,
            wastedBytes: 18204,
          },
        ],
      },
    },
  ];
  return run;
}

test("image delivery: runs that lost the ratio are compared again with it, however many there are", () => {
  // CI run 51750860328: two of /ar/'s three runs compared the arch (1200 px, right for its
  // 505 px box at 1.75) to the box itself
  const arch = { file: [1200, 900], box: [505, 379], bytes: 22130 };
  const runs = [homeRun(0, 1000), listing(arch), listing(arch)];
  assert.equal(imageDelivery(config(), runs).length, 1, "as Lighthouse gave them");
  assert.deepEqual(runs.map(atRatio), [false, true, true]);
  assert.deepEqual(imageDelivery(config(), runs), []);
});

test("image delivery: an image too big at the ratio too stays listed", () => {
  // the control's own: 300 px for a 48 px box
  const big = listing({ file: [300, 300], box: [48, 48], bytes: 270000, srcset: false });
  assert.equal(atRatio(big), true);
  assert.equal(imageDelivery(config(), [big]).length, 1);
  // a run that kept the ratio is left as it is
  const kept = listing({ file: [1200, 900], box: [288, 216], shown: [504, 378], bytes: 22130 });
  const before = structuredClone(kept);
  assert.equal(atRatio(kept), false);
  assert.deepEqual(kept, before);
  assert.equal(imageDelivery(config(), [kept]).length, 1);
});

test("image delivery: an image right for the ratio stays listed for its compression", () => {
  const run = listing({ file: [1200, 900], box: [505, 379], bytes: 22130 });
  const item = run.audits["image-delivery-insight"].details.items[0];
  const format = {
    reason: "Increasing the image compression factor could help.",
    wastedBytes: 90000,
  };
  item.subItems.items.push(format);
  assert.equal(atRatio(run), true);
  assert.deepEqual(run.audits["image-delivery-insight"].details.items, [item]);
  assert.deepEqual(item.subItems.items, [format]);
  assert.equal(imageDelivery(config(), [run]).length, 1);
});

test("the control's oversized image: a real PNG, 300 px square, too noisy to compress", () => {
  const png = noisePng(300);
  assert.deepEqual([...png.subarray(0, 8)], [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]);
  assert.equal(png.toString("ascii", 12, 16), "IHDR");
  assert.equal(png.readUInt32BE(16), 300);
  assert.equal(png.readUInt32BE(20), 300);
  // each chunk's CRC is right, so a browser decodes it
  for (let at = 8; at < png.length; ) {
    const len = png.readUInt32BE(at);
    const body = png.subarray(at + 4, at + 8 + len);
    assert.equal(png.readUInt32BE(at + 8 + len), zlib.crc32(body));
    at += 12 + len;
  }
  // 270 000 bytes of pixels: shown at 48 px (84 device px), Lighthouse's savings are far
  // above its 4 KB threshold in any run, with or without the DPR
  assert.ok(png.length > 250_000, `${png.length} bytes`);
});
