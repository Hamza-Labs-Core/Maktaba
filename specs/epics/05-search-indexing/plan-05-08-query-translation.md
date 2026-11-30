# Plan 5.8 — Cross-language keyword search — implementation

> Implementation plan for [story-05-08-query-translation.md](story-05-08-query-translation.md).
> It ends the deferral of query translation in the [epic README](README.md) (architecture
> Appendix B): retrieval across languages was meaning search's alone (Plan 5.3); keyword
> search now crosses them too. Owns migration slot 0241.

---

## 0. Decisions

| # | Decision | Rationale |
|---|----------|-----------|
| D1 | **Model: Helsinki-NLP opus-mt-ar-en and opus-mt-en-ar** (Marian, Apache-2.0), converted to CTranslate2 int8 and run on the CPU. Measured on an Apple Silicon Mac: 78 MB on disk per direction (156 MB both), about 236 MB peak resident for a process that loads only CTranslate2 and one model (the second adds about one more model's worth), 20–60 ms a query. NLLB-200-distilled-600M was the alternative: about 600 MB int8 and 2–3× slower per query, for 200 languages a two-language library does not use. | A search waits for its translation; a small two-way model keeps that wait in tens of milliseconds and the memory low beside Whisper and e5. |
| D2 | **Converted on the home, once, from the official repositories pinned to a commit** (`ModelSpec.revision`), with CTranslate2's `TransformersConverter` (it reads the PyTorch weights through transformers and torch, which the `search` extra already installs for sentence-transformers). The download goes to a folder of its own, deleted after the conversion; the result lands atomically in `$MAKTABA_MODELS_DIR/translate/<repo>--ct2-int8/` with a completion marker. The download sends no Hugging Face token (public repositories: a stale saved token refused it in testing). | The third-party CTranslate2 conversions on the Hub are inconsistent (one of the two directions has no `model.bin`) and unpinned. Converting from Helsinki-NLP's own repositories at a fixed commit makes the weights reproducible. Conversion peaks at about 1.6 GB of memory for a few seconds, once per model. |
| D3 | **Served by the pipeline's gRPC server, next to `SemanticSearch`**: a `Translate({q, source, target, model}) -> {text, model}` method on the JSON-on-gRPC service (the same shim as every other method). The API calls the process that answers `SemanticSearch` (the index worker when there is one, `MAKTABA_PIPELINE_SEARCH_ADDR`), because that process loads the search models. | One place for the search models; a pipeline process that serves no search (`MAKTABA_PIPELINE_SEMANTIC=off`) loads neither. |
| D4 | **The API names the model** (`translateModels` in `api/internal/handlers/search/translate.go`; the pipeline's `MODELS` holds the same ids and refuses another). The cache key carries it. | The API can key its caches before it calls; a model change is a new id, so cached translations of an older model are never served (no flush needed). |
| D5 | **Lazy, never blocking**: the first `Translate` of a direction starts the load (conversion included) in a thread and answers `translation model loading` at once; the search runs without the translation and says `loading`. A failed load answers "not configured" for 10 minutes, then is tried again. | A search never waits for a download or a conversion. |
| D6 | **Two caches**: an in-process LRU in the API (`perf.Cache`, 5,000 entries, an hour; flushable by name `search_translate` like the others), then `search_translations` (slot 0241), then the model. A model answer is written to the table on its own 500 ms deadline. The model's empty or unchanged answer is cached too. | Each query is put to the model once per home; a restart or a second API process reads the table. |
| D7 | **Fail open within 1.5 s** (`DefaultTranslateBudget`, the table lookup included). The translation is fetched at the same time as the original query's legs; the keyword legs then search the translation (it costs at most the budget). One attempt, outside the pipeline client's breaker and retries: a slow model must not open the breaker semantic search and transcription share. "Not configured" turns translation off for a minute (no call per search). | A search is never failed and never noticeably slowed by translation. |
| D8 | **Merge**: the original query's keyword list first, in its order; then each translation's matches the original missed, in their order, scored just below the original's lowest score, so the later sort by score (`tiesByAdded`) keeps them there. Hybrid fusion takes the merged keyword list as its keyword ranking (by rank, as before). Titles merge the same way. | Exact matches in the query's own language rank first; translated matches add recall without displacing them. |
| D9 | **Language detection by letters**: most letters Arabic → `ar` (translate to `en`), most Latin → `en` (to `ar`); otherwise, or over 200 characters, no translation. `semantic` mode does not translate. | The libraries are Arabic and English; meaning search already crosses languages. |
| D10 | **The kept search remembers its translations** (in the saved result set's JSON, `tr`): a video found by the translation reads its passages with it (`keywordLines` for the videos the query's own lines left without any), highlighted by the translation's words; titles too. | A page or a reopened search shows the same passages as the first answer. No new column. |
| D11 | **No new permission.** Every translated leg calls the same functions with the same `Filters` (the caller's libraries already intersected) and context (the restricted-account clause), so `libraryWhere`/`whereVideos`/`limitWhere` apply unchanged. The test checks the totals and facets, not only the rendered cards (the cards re-check libraries on read, which hid a leak from a first version of the test). | A translated query is just another keyword query under the caller's scope. |

## 1. Wire

- `POST /api/search` adds `translations: [{source, target, text}]` (omitted when none) and
  `translation_skipped: "unavailable" | "loading" | "timeout" | "error"` (omitted when not
  skipped).
- `GET /api/search/results/{sid}` adds `translations`.
- Pipeline `Translate`: request `{q, source, target, model}`; answer `{text, model}` or the
  in-band `{error}` (`translation model loading (…)`, `translation backend not configured
  (…)`, `translate: model … is not served`).

## 2. Schema (slot 0241)

`search_translations (query_norm, source_lang, target_lang, model, translation,
created_at_ms)`, primary key on the first four; no user, no library. Revoked from
`maktaba_worker`; copied to a machine's replica (reviewed in `copyReviewed`). SQLite twin:
the same table.

## 3. Clients

The web Search page, the Android Player (shared `SearchModel` in `apps/android/core`) and the
Apple Player (`MaktabaKit`'s `SearchAnswer` / `SearchModel.Results`) read `translations` and
show "Also searched: …" / "بحثنا أيضًا عن: …" quietly under the results' notes. A skipped
translation shows nothing.

- **Android TV** (`apps/tv/android`): the same shared `SearchModel` (`SearchAnswer.alsoSearched`);
  the line sits under Did you mean (`tv-also-searched`). Done.
- **Desktop Player** (`apps/desktop-player`): its own `SearchModel` keeps `alsoSearched` the same
  way; the line follows the results' notes (`also-searched`). Done.
- **Roku** (`apps/tv/roku`): `SearchAlsoSearched` / `SearchAlsoSearchedLine` in
  `source/search.brs`; a label under Did you mean, hidden on AI mode's tab. Done.

## 4. Open

- Languages beyond Arabic and English need their own model pairs (or NLLB) and a detector
  beyond the script.
