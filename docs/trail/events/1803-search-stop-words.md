---
schema: 1
kind: pr
pr: 1803
title: "Keyword search ranked videos on stop words like how and to"
date: 2026-11-29
session: f1fe8a06-a346-4194-85b6-fecb6289c234
agent: claude-code
---

## What happened
- After #1801, "how to pray" on the home still listed 13 videos in its first 20 that never say
  "pray". The exact BM25 index (`maktaba_search`) has no stop words. The library is mostly
  Arabic, so "how" and "to" are rare there and BM25 weighed them above "pray". One Arabic video
  with an English title saying "how" 12 times scored 17.9 with no "pray" in it. The stemmed
  index drops English stop words but no Arabic ones: كيف scored 0.94 a document against 1.98 for
  الصلاة. Snowball stems "prayer" as `prayer`, so "pray" never found it.
- Fix, on the query side only: a query's stop words (english.stop plus Arabic particles,
  pronouns and question words) are dropped when it has a content word. Each content word is
  scored on its own, and a video holding more of them ranks first. Each word also searches for
  the dictionary's words starting with it (`search_terms`: prayer, prayers). The page counts a
  line that says any content word, so a top video has its lines counted.
- On live, read-only, the new ranking's first 20 for "how to pray" all say "pray" or a form
  of it (7 of 20 before).

## What we learned
- IDF is a property of the library, not of the language. In a mostly Arabic library, English
  function words are rare and weigh a lot, so stop words must be dropped by list, not left to
  IDF.
- A per-row LIKE pattern (from `unnest`) is no index condition: the prefix lookup read the
  whole dictionary (9.9 s on live). A byte range (`~>=~` / `~<~`) uses
  `search_terms_term_prefix`: about 20 ms a word under load.
- A BM25 query written with a CTE parameter instead of a literal lost the index scan and scored
  every document: it ran over 2 minutes on live before it was cancelled. Use literal query text
  and a `statement_timeout` when checking on live.
- The Arabic stem path is not consistent for words ending in ة: الصلاة stems to `صلاه`, while
  للصلاة and صلاته stem to `صلا`, because `maktaba_stem_prepare` strips لل/بال/وال but leaves a
  bare ال to Snowball. Fixing it means rebuilding `stem_text`, so it is left for a follow-up.

## Keep doing
- Measure the cause on live data before changing code: per-word BM25 scores of the top results
  showed the stop words' weight at once.
- Check that the new test fails on main: it ranked "how to cook" above "pray".
