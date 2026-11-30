---
schema: 1
kind: pr
pr: 1840
title: "maktaba.tv's image-delivery bar judges the median of its runs: a run that lost the emulated DPR no longer fails the home page"
date: 2026-11-30
session: 51cb0e68-200b-4212-8a14-bdf2e18b4a9b
agent: claude-code
---

## What happened
- `website / lighthouse` failed on main with `image-delivery-insight is 5` on `/` (run
  46392081649) and `/ar/` (run 46388899105), with no image change; a later commit passed. Main
  CI is a release gate, so each flake blocked a tag.
- The reports showed the cause. In the failing run every screenshot's displayed size was its CSS
  size (the TV shot 960x540 shown at 369x207). Lighthouse 13.6's trace engine scales paints by the
  emulated DPR (1.75), read from the trace's first `PaintTimingVisualizer::Viewport` event. When
  that event is missing it skips the correction silently. lhci's `median-run` picks its run by
  FCP and TTI, so it sometimes judged that run.
- Across 11 CI jobs (66 home-page runs), 4 runs (about 6%) listed all five shots, never two in
  one job; every other run listed 0. Locally (macOS) 30 of 30 runs listed 0.
- #1840: `image-delivery-insight` uses `aggregationMethod: "median"` (the median of the runs'
  counts). The control gains a page at `/` with a 300 px noise PNG drawn 48 px wide, which the bar
  must refuse. Tests feed lhci's own assertion code the failing pattern (it passes, and the old
  rule fails it) and an image listed in most runs or a single run (it fails).

## What we learned
- A Lighthouse insight can depend on trace metadata that some runs lack. When the same bytes
  pass in two runs and fail in a third, read the report's numbers (here, the displayed
  dimensions) before suspecting the images.
- `median-run` judges every audit on the run picked for its timings. An audit that a run can get
  wrong for its own reasons needs `median` over its own values.

## Keep doing
- Read the uploaded reports of each run, not just the median, and back each rule with a
  positive control that must fail.

## Stop doing
- Judging a per-run, trace-derived list on one run chosen by unrelated metrics.

## Open
- The missing viewport event is upstream (Lighthouse/Chrome on the Linux runner). If a fix ships
  there, the median stays correct either way.
