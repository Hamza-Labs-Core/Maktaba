# Story 62.10 — Correction rules as a stage on transcript.ready

> Epic 62 · Phase 3 · Depends on: 62.07 · Needed by: 62.12

## Why

Correction rules are applied inside the transcription plugin's commit:
`apply_correction_rules` in
`plugins/first-party/transcription/src/maktaba_fp_transcription/stages/transcribe.py:1436`
and `second_listen.py:370`, calling
`pipeline/src/maktaba_pipeline/transcript/rules.py:291`. That makes review logic part of
transcription, and turning review off would not stop it.

## Description

### 1. The stage `review_rules`

A stage of `tv.maktaba.review` (subject `video`, pool `cpu`), with
`[[stage.trigger]] event = "transcript.ready"` and `event = "transcript.revised"`. It runs
`apply_rules` on the video's active transcript: `auto_apply` rules write `transcript_edits`
(one `batch_id` per run) and enqueue `subtitle_gen` and `index` for touched segments only;
`suggest` rules write `word_flags` as today. Its fingerprint is the transcript's `revision`
and a digest of the enabled rules in scope, so a rule edited later does not re-run across
the library on its own (that is a fix run, 62.09: the rules screen's **Apply to existing
transcripts** starts one).

### 2. The new core event `transcript.revised`

`pipeline/src/maktaba_pipeline/plugins/data/events.toml` gains `transcript.revised`
(subject `video`, stage `second_listen`, `map = "same"`), emitted when second listen commits
a new transcript.

### 3. Transcription stops applying rules

The two calls are removed; `carry_over_edits` stays (it keeps human edits across
re-transcription, which is the transcript's own concern). The transcription manifest's
`db.write` (`plugins/first-party/transcription/manifest.toml:21`) drops `correction_rules`,
and drops `word_flags` unless a statement it keeps still writes it (the 54.24 statements
check decides).

### 4. Order and cost

Subtitles and the index may now be built once before the rules' fixes and rebuilt for the
touched segments. The story measures, on the parity corpus with the current rules, how many
videos get a second `subtitle_gen` and how many segments are re-indexed, and records it in
the PR.

### 5. Off

With the plugin off, `review_rules` jobs wait parked; turning it on applies the rules to every
transcript made meanwhile.

## Acceptance criteria

- **Given** an `auto_apply` rule and a new transcript containing its wrong word, **then**
  after `review_rules` the active transcript holds the right word, one `transcript_edits` row
  per span exists, and the rule's `hits` grew.
- **Given** the plugin off while 30 videos are transcribed, **then** 30 `review_rules` jobs
  wait, and they run when it is turned on.
- **Given** a second listen that rewrites a transcript, **then** `transcript.revised` fires and
  the rules apply to the new transcript.
- The transcription plugin's parity proof passes with the rule calls removed (rules off in
  the corpus).

## Test plan

- Python: `review_rules` tests (scope precedence, `auto_apply`, `suggest`, fingerprint).
- Python: an events test that `second_listen` emits `transcript.revised` once per commit.
- Integration: transcribe a fixture video with the plugin on and off.
