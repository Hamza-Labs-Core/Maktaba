---
schema: 1
kind: pr
pr: 1814
title: "The title list still matched a query's stop words"
date: 2026-11-30
session: 4d5b6e0d-c6d9-4f04-84fc-0257b8bcfdf7
agent: claude-code
---

## What happened
- A native-app search end-to-end run of story 5.8 (#1810: the query translated once per
  search, "Also searched: …" / «بحثنا أيضًا عن: …») on a branch stack with a scratch
  PostgreSQL 18 + pg_textsearch. Checked in the Android Player (phone), the Apple Player
  (throwaway iOS simulator), Android TV, tvOS and the web at 390 px, in English and Arabic.
- Passed: "patience" finds the Arabic الصبر video with "Also searched: الصبر"; الصلاة finds
  للصلاة, صلاته and the English prayer video (#1807); match counts are real (#1801); with the
  pipeline stopped, the original-language hits come back with `translation_skipped: error`
  and no line, as the spec says.
- Found: since #1803 stop words carry no weight in the ranking and the line counts, but the
  Titles list still matched the whole query as one substring. "the prayer" listed no
  "On Patience and Prayer" under Titles while "prayer" did. Fix: `runTitles` matches
  `contentQuery(q)`; the similarity that orders titles is still the whole query's.

## What we learned
- The bundled PostgreSQL 16 (`server/postgres/`) has no pg_textsearch, so a branch stack on it
  never runs the BM25 path: الصلاة did not find للصلاة there. Homes run `server/postgres-18/`
  with `shared_preload_libraries=pg_textsearch` and the extension in schema `textsearch`; a
  stack that tests keyword search must use those binaries.
- A query's translation is cached in `search_translations` (slot 0241). To see the pipeline-down
  path, search for a word never translated before.
- tvOS XCUITest against a real home waits 60 s per step when the app never reports idle, and
  the shared sign-in helper only knows the English keyboard's next/done and cannot reach Sign
  in in the right-to-left layout, so an Arabic tvOS run against a real home did not finish.

## Keep doing
- Check every client in both languages against one scratch home, then fix the server once.
