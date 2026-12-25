---
schema: 1
kind: pr
pr: 1801
title: "Search said 0 matches for every video found through its transcript"
date: 2026-11-29
session: dae758d8-9de3-42be-92f3-96b098e94b3f
agent: claude-code
---

## What happened
- On the home (v0.3.169) every search result said "0 matches". `search_runs` saved each video
  as `n: 0, l: true`. `l` marks a video BM25 ranked by its search document: the search does not
  count its lines, and the page that shows it counts them (`normalisedLines`) within a 60 ms
  budget.
- The home ran at a load average of 44 while the keyword index rebuilt (8.5k of 148k documents).
  Reading a 20-video page's 17k lines took about 350 ms, so every page ran past the budget. The
  fallback (`ftsPassages`) returned passages but no counts, so those videos read 0. It also
  matched only lines saying every word: "how to pray" found no line in a video with 8 lines
  saying "pray".
- Fix: the line path returns per-video counts. For document-ranked videos a line matches when
  it says every non-stop word of the query, or a word starting with it. The page's own lines are
  read directly: through the GIN index, `الصلاة:*` took 7.5 s on the home, and the page scan took
  200–330 ms. Sort by matches counts the same words without the prefix, on the index.
- Hybrid was `degraded` because the meaning search timed out at its 200 ms budget
  (`search_semantic_degraded`). Android and Apple already said so. The web page now does too, in
  English and Arabic. All three clients show no count instead of "0 matches".

## What we learned
- A budgeted fast path needs a fallback that gives the same fields. The comment said "past it
  the page shows the line path's passages and counts", but the line path had no counts for
  document-ranked videos.
- A BM25 document matches words anywhere in a video. A line count that needs every word on one
  line disagrees with it for any query of more than one word.
- Check a tsquery's plan on the live data before shipping it. A prefix of a common Arabic word
  through the GIN index reads millions of entries. A `MATERIALIZED` CTE of the page's lines keeps
  the cost bounded by the page.

## Keep doing
- Reproduce on live data read-only first: one video's line counts under each query shape showed
  the cause before any code changed.
