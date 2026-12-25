# Story 5.8 — Cross-language keyword search: the query translated once per search

## Description

Keyword search (Postgres full-text search, BM25 and `pg_trgm` titles) matches only words in
the query's own language: an English query never finds a passage spoken in Arabic, and the
reverse. Meaning search already crosses languages (multilingual e5, Story 5.3). This story
translates each search's query once, into the library's other language, with a model that
runs on the home, and searches the keyword indexes with the query or its translation.

## Acceptance criteria

- A search in `fts` or `hybrid` mode translates its query once: Arabic letters → English,
  Latin letters → Arabic (most letters decide; a query of neither, or of more than 200
  characters, is not translated). `semantic` mode does not translate (meaning search
  crosses languages already).
- The keyword legs (transcripts and titles) search the original query and the translation,
  each with the request's filters and the caller's library scope. The lists are merged and
  de-duplicated: every match of the original query ranks before every match found only by
  the translation.
- A video found only by the translation shows its passages and title marked by the
  translation's words; its kept search (`search_id`) pages and passages read them the same
  way.
- The model is local: the pipeline's `Translate` RPC (opus-mt ar↔en through CTranslate2,
  int8 on the CPU), served by the process that answers `SemanticSearch`. A query never
  leaves the home. The model loads on its first use, in a thread; it sits behind the
  pipeline's `search` extra, and a pipeline without it answers "not configured".
- A translation is asked of the model once per (normalised query, source language, target
  language, model id): an in-process LRU in the API, and `search_translations` (slot 0241)
  behind it. A cache hit makes no gRPC call. A new model id is a new key.
- Translation fails open. No translator, the model missing or loading, the pipeline down or
  later than the budget (1.5 s, the cache lookup included): the search runs on the query
  alone, and the response says why in `translation_skipped` (`unavailable`, `loading`,
  `timeout`, `error`). A missing model is not asked again for a minute. The original
  query's legs run while the translation is fetched.
- `POST /api/search` and `GET /api/search/results/{sid}` carry `translations`
  (`[{source, target, text}]`). The web Search page, the Android and Apple Players,
  Android TV, Roku and the Desktop Player show a quiet line, "Also searched: …", in English
  and Arabic.
- No new permission: the translated legs run through the same library filter
  (`libraryWhere`, the request's library scope and the restricted-account clause) as the
  query's. A translated query never surfaces, counts or facets a library the caller cannot
  see.

## Test cases

- `TestTranslateQuery_CachesAndKeysByModel` — the LRU answers a repeat, `search_translations`
  answers a new process, a new model id misses both (one model call each time).
- `TestTranslateQuery_FailsOpen` — late, failing, loading and missing models each skip with
  their reason; a missing model is not asked again within the backoff.
- `TestMergeTranslated` — original matches first, translated after, below the original's
  lowest score, de-duplicated, limited.
- `TestSearch_TranslatedQueryFindsTheOtherLanguage` (SQLite) and
  `TestSearch_TranslatedQueryPostgres` — an English query finds the Arabic passage, marked by
  the translation; the English match ranks first; one model call for a search and its
  repeat.
- `TestSearch_TranslatedQueryKeepsTheLibraryFilter` — a restricted caller never sees, counts
  or facets library B's video found through the translation (fails when the translated leg
  drops the filters).
- `TestSearch_TranslationTimeoutFailsOpen` — a translator that never answers costs the search
  at most the budget; the results are the query's own.
- `pipeline/tests/search/test_translate.py` — the translator with a fake model: the target
  token, the lazy load that never waits, a failed load and its retry, the RPC's checks.
- `TestSlot0241*` — the table up and down on Postgres and SQLite, its key, no rights for
  `maktaba_worker`.

## Edge cases

- **The model gives the query back** (a name, a number): no translation is searched, and the
  answer is still cached.
- **Punctuation around the answer** ("Patience.", « … »): stripped by the pipeline.
- **A mixed-script query**: translated from the script of most of its letters.
- **The pipeline without the `search` extra**: `unavailable`, and searches skip translation
  without a call for a minute at a time.
