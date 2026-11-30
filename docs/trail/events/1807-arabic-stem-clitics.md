---
schema: 1
kind: pr
pr: 1807
title: "An Arabic word stemmed one way with ال and another way with its other clitics"
date: 2026-11-29
session: c0eae04d-24da-4361-9293-fa9329afee6d
agent: claude-code
---

## What happened
- #1803 found it: the stemmed keyword index gave الصلاة the stem `صلاه`, and للصلاة, صلاة and
  صلاته the stem `صلا`, so a search for one form missed videos saying only another.
  `maktaba_stem_prepare` (slot 0231) stripped وال بال فال كال لل before Snowball but left a
  bare ال to it. Snowball keeps the last ه of a word it strips ال from, and strips a final ه
  as a pronoun otherwise. `maktaba_normalize` folds ة to ه first, so every word ending in ة
  stemmed two ways. On the home's 30,000 commonest words, only 67% of bare/ال pairs shared a
  stem. It also stemmed والله and بالله to `له`, and نعمة to `عم`.
- Fix (slot 0240): `maktaba_stem_prepare` strips every definite prefix itself, before
  Snowball, with و or ف before them too. The الله forms stay الله, and ي ت ن are not taken
  from a four-letter word ending in ه. Now 97% of the pairs agree. `KEYWORD_INDEX_VERSION` 3
  writes every document again so its stored `stem_text` follows the new function, and the
  `search_terms` counts do not move. On SQLite, a one-word Arabic query's line search looks
  for the word's core (`textnorm.Core`).
- The bump was merged while the home was still rebuilding: 81,266 jobs were pending and about
  24,000 documents were written. Jobs run after the update write v3 once. Only the documents
  written before it are written again.

## What we learned
- A STORED generated column keeps the value it was written with when its function changes.
  PostgreSQL 18 recomputes it only on an UPDATE that sets a column it reads (an UPDATE of
  `doc_version` alone left `stem_text` as it was). Changing a function behind a stored column
  means rewriting the rows, and the keyword_index stage's UPDATE sets title, speakers and body.
- When a stemmer is fed pre-processed text, check what it does with the input it would have
  stripped itself. A flag Snowball sets on stripping ال changed its suffix rules, so stripping
  some prefixes before it and leaving others made the output inconsistent.
- The sooner a version bump ships during a rebuild, the less work is done twice: a job builds
  the document with the code present when it runs, not when it was queued.

- A stage version bump also changes `shared/plugins/graph.golden.json` (`graph_golden.py
  --write`), and a new migration slot also raises the SchemaRev test floors in the API, the
  streaming node and the pipeline, and the stage's seed row in `job_stages` must be raised by a
  migration (as slot 0235 did for version 2: `test_seed_matches_graph`). #1807 failed `plugins / first-party` and
  `affected-tests` and `integration / pipeline` on these.
- Changing a function's output, keeping its signature, is additive for the previous release's
  code, but not for its tests that pin the old output. compat-prev ran v0.3.169's
  `TestSlot0234UpAndDownOnPostgres`, which pins slot 0231's `stem_text`, and it failed. A
  test-only patch in `tools/compat-prev/testfixes/below-schema-0240` fixes it. The same run's
  tvchange `TestControllerGivesItsLockBackWhenItStops` failure was a flake: it passed 5 of 5
  on the same database.

## Keep doing
- Measure a stemming change against real vocabulary (read-only: the home's `search_terms`,
  via its df index) before and after. The pair agreement rate showed the size of the gap and
  checked the new function for regressions.
- Check that the new tests fail with the old migration moved aside.
