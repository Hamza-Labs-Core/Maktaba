---
schema: 1
kind: pr
pr: 1810
title: "Keyword search translates the query once, on the home, and searches both languages"
date: 2026-11-29
session: 85b58764-b204-4cd7-a84c-d39ccacd77a2
agent: claude-code
---

## What happened
- Story 5.8: an `fts` or `hybrid` search translates its query (Arabic to English, Latin to Arabic,
  by most letters) and the keyword legs, transcripts and titles, search the query or the
  translation. The original query's matches rank first; the translation's follow, scored just
  below the original's lowest. The kept search remembers the translations (`tr` in the saved set),
  so its pages read the same passages.
- The model is opus-mt ar-en and en-ar, converted on the home to CTranslate2 int8 from Helsinki-NLP's
  repositories at a pinned commit, served by the pipeline's new `Translate` RPC beside
  `SemanticSearch`, loaded in a thread on first use. Measured: 78 MB on disk a direction, about
  236 MB peak resident for a process with one model loaded, 20–60 ms a query, about 1.6 GB once
  for the conversion.
- An LRU in the API, then `search_translations` (slot 0241), keyed by normalised query, languages
  and model id. Fails open within 1.5 s with `translation_skipped`; the call skips the pipeline
  client's breaker.
- The web, Android Player and Apple Player show "Also searched: …".

## What we learned
- The first library-filter test passed with the filters taken out: the cards re-check libraries on
  read and hid the leak. A role test of a search checks totals and facets, not the rendered cards.
- Merging main moved #1807's `sqliteMarks` call into the translation loop with no conflict: its
  context matched code this branch had moved into `keywordLines`. A clean merge of a refactored
  function needs its tests run, not only its build.
- The third-party CTranslate2 conversions on the Hub are unpinned and one lacks `model.bin`;
  converting from the original repository at a commit is reproducible. A stale saved Hugging Face
  token refuses even a public download: send none (`token=False`).
- `snapshot_download` leaves the PyTorch weights in the shared cache unless given a `cache_dir` of
  its own, removed after.

## Keep doing
- A negative control for every scope test: remove the filter, see the test fail.

## Open
- The Android TV, Roku and Desktop Player search screens do not show the line yet.
- Languages beyond Arabic and English need other model pairs and a detector beyond the script.
