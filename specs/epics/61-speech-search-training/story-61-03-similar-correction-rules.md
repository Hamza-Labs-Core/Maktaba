# Story 61.03 — Find Similar Everywhere & Learned Correction Rules

> Epic 61 · Phase 1 · Depends on: 61.01 · Gates: rapid corpus-wide cleanup and recurring-error prevention

## Why

Islamic lecture libraries repeat the same scholars, book titles, chains of narration, and Arabic terms thousands of times. Today, `ApplyToSameKey` in Epic 52 only touches other *open `word_flags`* with the exact same folded single-word key; unflagged segments across the library are untouched, multi-word phrases cannot be bulk-fixed, and recurring mistakes reappear on every newly transcribed video.

## Description

### 1. Find Similar Everywhere API (`api/internal/handlers/review/similar.go`)
- `POST /api/review/similar/search`: accepts `{query, language?, match_modes?: ["exact","folded","fuzzy","word_flags"], library_id?, speaker_id?, limit?, cursor?}`:
  - **`exact`**: literal substring/word-boundary matches in active `transcript_segments`.
  - **`folded`**: Arabic-normalized matches (stripping harakat/tatweel/bidi, unifying hamza/ta-marbuta/ya via `review.Key`) using token-aligned span extraction — never relying on `pg_trgm` alone on `--locale=C` databases.
  - **`fuzzy`**: edit-distance ≤ 1 (Damerau-Levenshtein) matches on candidate segments narrowed by `word_flags` keys, `vocab_pairs`, and folded prefix/token matching.
  - **`word_flags`**: open `word_flags` matching by `key` or containing the query in `candidates`.
  - Returns paginated matches with `transcript_id`, `video_id`, `video_title`, `library_id`, `segment_seq`, `char_start`, `char_len`, `matched_text`, `context`, `match_kind`, `start_sec`, `end_sec`, `direction`, and a signed audio clip URL for immediate auditioning.
- `POST /api/review/similar/apply`: accepts `{replacement, items: [{transcript_id, segment_seq, char_start, char_len, before, flag_id?}], create_rule?: {...}}`:
  - Applies every selected item under a single `batch_id` via `transcript.ApplyEdit` using per-item savepoints so one stale segment does not abort unrelated matches; reports `{batch_id, applied, skipped_stale, rule_id?}`.
  - The entire batch is undoable in one call via the existing `POST /api/review/batches/{id}/undo`.

### 2. Learned Correction Rules API & Pipeline (`api/internal/handlers/review/rules.go`, `pipeline/src/maktaba_pipeline/transcript/rules.py`)
- CRUD endpoints `/api/review/rules` (`GET`, `POST`, `PUT /{id}`, `DELETE /{id}`) for `correction_rules` (`wrong`, `right_text`, `scope`: `speaker` | `channel` | `library` | `global`, `scope_id`, `match_mode`: `exact` | `folded`, `action`: `suggest` | `auto_apply`, `enabled`).
- Pipeline post-pass `maktaba_pipeline.transcript.rules.apply_rules(db, transcript_id, library_id, channel_id, speaker_ids, language)`:
  - Resolves rules in precedence order `speaker > channel > library > global`.
  - For `auto_apply` rules: finds whole-word exact or folded spans via `transcript.edits.find_spans`, updates `transcript_segments` + `word_data`, writes durable `transcript_edits` rows (with `before`, `after`, `batch_id`), bumps `transcripts.revision`, and increments `correction_rules.hits`.
  - For `suggest` rules: emits high-priority `word_flags` with reason `near_vocabulary` and the rule's `right_text` as first candidate (`source: "correction_rule"`).
  - Wired into `transcribe` / `word_check` cleanly without breaking existing fingerprints when no rules exist.

### 3. Web UI (`web/src/pages/review/Similar.tsx`, `web/src/pages/review/Rules.tsx`)
- "Find similar" trigger after any fix in `/review`, `WordPicker`, or `/review/studio`.
- Bulk review screen `/review/similar`: filter by match mode/library/speaker, inline audio play button per match, check/uncheck matches, apply all checked in one batch with undo toast, and one-click "Save as rule".
- Rules manager `/review/rules`: list, filter, add, edit, toggle `suggest` vs `auto_apply`, enable/disable, delete, in English and Arabic.

## Acceptance Criteria

- Searching Arabic text with variant hamza/harakat/ta-marbuta finds folded matches reliably on both `--locale=C` Postgres and SQLite test fixtures.
- Bulk apply creates one `batch_id` across all edited `transcript_edits` rows, skips stale rows cleanly, and `POST /api/review/batches/{id}/undo` reverts the entire batch.
- Pipeline `apply_rules` respects scope precedence (`speaker > channel > library > global`), applies `auto_apply` rules as durable `transcript_edits` with shifted `word_data`, and creates `word_flags` for `suggest` rules.
- Full Go, Python, and Web tests pass in the same PR.
