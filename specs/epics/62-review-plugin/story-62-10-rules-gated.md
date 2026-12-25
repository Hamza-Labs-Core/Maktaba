# Story 62.10 — Rules stay in the transcript commit, gated on review

> Epic 62 · Phase 3 · Depends on: 62.07, 62.09 (slot 0248: the `rules_skipped` index) · Needed by: 62.11

## Why

Correction rules are applied in the transcription plugin's commit, so a new transcript is
saved already fixed, before its subtitles and index are built
(`plugins/first-party/transcription/src/maktaba_fp_transcription/stages/transcribe.py:1435-1445`,
`second_listen.py:369-378`, calling `pipeline/src/maktaba_pipeline/transcript/rules.py:291`).
Moving them into a separate stage would rebuild subtitles and the index after the fact, so
that move is deferred. The calls stay where they are, and they must stop when review is off.

## Description

### 1. The gate

- The worker adds `review_on` to the job frame of `transcribe` and `second_listen`; only the
  job frame reaches the plugin runner, not process-global state.
- `review_on` is the **home's** own state of `review.words`: `_own` over the home's
  `desired()` rows (`pipeline/src/maktaba_pipeline/components/stages.py:109-112`) answers
  ON. That is: no `components` row (`shared/db/migrations/0178_components.sql:40`) at all,
  which is every home that never touched the switch, or a row with `want = 'enabled'` and no
  hold. It is not this machine's gate (`machine_reasons`,
  `pipeline/src/maktaba_pipeline/components/stages.py:218`). `review.words` is limited to
  some platforms and bundles (`shared/components/catalog.toml:322-324`), so a machine that
  cannot run `word_check` would otherwise read review as off and skip rules the home wants
  applied.
- When `review_on` is false, `apply_correction_rules` applies nothing. Instead it sets
  `transcripts.metadata.rules_skipped = true` on the new transcript, in the same savepoint.
  When `review_on` is true it applies the rules as today, and the transcript carries no mark.
  `carry_over_edits` always runs, because it keeps human edits and is the transcript's own
  concern.
- On a SQLite home there is no catch-up (fix runs are Postgres-only, README §8.5), so the
  commit skips the rules without marking.
- Nothing else changes in the transcription plugin. Its `db.write` keeps `correction_rules`
  and `word_flags` for these calls.

### 2. Rules from fix runs and the rules screen

- A rule made by **Also fix future transcripts** (62.09) applies here to every new transcript
  in its scope: `auto_apply` writes edits, `suggest` writes flags.
- The `rules` screen's **Apply to existing transcripts** starts a fix run (62.09) from the
  rule's wrong and right text, its mode and its library. A global rule starts one run per
  library, and only an admin may start it.
- **Catch-up.** While any active transcript is marked `rules_skipped`, the `runs` screen
  offers **Apply rules to transcripts made while Review & correct was off**, with the count
  of marked transcripts per library. It starts one group of fix runs, one per enabled
  `auto_apply` rule and library in the rule's scope. Each run carries the rule (`rule_id`,
  `rule_scope`, `rule_scope_id`), has `only_rules_skipped = true`, and lists only the
  videos whose active transcript is marked and lies in that scope: the library, the channel
  or the speaker (62.09). When every run of the group has finished, the op clears the mark
  on the transcripts the group listed. `suggest` rules are not caught up, because they only
  propose flags and `word_check` still checks those transcripts.
- **Nothing to apply.** A marked transcript that no enabled `auto_apply` rule covers (none
  for its library, its channel, its speakers, or globally) would keep its mark for ever. So
  when review turns on, and again before the catch-up is offered, the op clears those marks
  without a run. When no enabled `auto_apply` rule exists at all, it clears every mark, and
  nothing is offered. The clearing is an `UPDATE` in batches of 5,000 with no cursor: each batch takes
  the next 5,000 transcripts still marked (cleared rows leave the partial `rules_skipped`
  index of slot 0248, so no transcript is skipped when one video holds several), each batch its own transaction, so it
  never holds a long lock on `transcripts`. The group's own clearing after its runs uses
  the same batches.
- The mark comes from the commit itself, not from the component's history: the components
  service audits only switch changes (`shared/components/store/store.go:410-430`), so it
  misses dependency-off, held and per-machine states.

### 3. Events

No event is added or changed. The canonical list is `shared/plugins/events.toml`.

## Acceptance criteria

- **Given** an `auto_apply` rule and review on, **when** a video is transcribed, **then** the
  saved transcript holds the right word and the rule's `hits` grew, as today.
- **Given** review off, **when** 30 videos are transcribed, **then** no rule is applied, no
  flag is written, and the 30 transcripts are marked `rules_skipped`. **When** it is turned
  on and the offered catch-up is started, **then** those 30 get the `auto_apply` fixes and
  lose the mark, and no other transcript is visited.
- **Given** review on at the home and a joined machine on a platform `review.words` does not
  support, **when** that machine transcribes, **then** the rules apply.
- **Given** a second listen with review on, **then** rules apply to the new transcript.
- **Given** a home that never touched the `review.words` switch (no `components` row),
  **when** a video is transcribed, **then** the rules apply and the transcript is not marked.
- **Given** 30 marked transcripts and no enabled `auto_apply` rule, **when** review is
  turned on, **then** the marks are cleared in batches and no catch-up is offered.

## Test plan

- Python: `apply_correction_rules` with `review_on` true and false, through `transcribe` and
  `second_listen`, and the mark written only when false.
- Python: `review_on` through `_own` (no row, enabled, held, installed, off), on a machine
  whose own gate is closed.
- Go: catch-up listing by library, channel and speaker scope; the marks cleared after the
  whole group; marks with no applicable rule cleared without a run, in batches (a 12,000
  mark fixture with batches of 5,000).
- The transcription plugin's parity proof with rules on and off.
