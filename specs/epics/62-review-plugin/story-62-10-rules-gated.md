# Story 62.10 — Rules stay in the transcript commit, gated on review

> Epic 62 · Phase 3 · Depends on: 62.07, 62.09 · Needed by: 62.11

## Why

Correction rules are applied in the transcription plugin's commit, so a new transcript is
saved already fixed, before its subtitles and index are built
(`plugins/first-party/transcription/src/maktaba_fp_transcription/stages/transcribe.py:1435-1445`,
`second_listen.py:369-378`, calling `pipeline/src/maktaba_pipeline/transcript/rules.py:291`).
Moving them into a separate stage would rebuild subtitles and the index after the fact, so
that move is deferred. The calls stay where they are, and they must stop when review is off.

## Description

### 1. The gate

- The worker adds `review_on` (whether component `review.words` is enabled and not held) to
  the job frame of `transcribe` and `second_listen`. Only the job frame reaches the plugin
  runner; process-global state does not.
- `apply_correction_rules` returns at once when `review_on` is false; `carry_over_edits`
  always runs, because it keeps human edits and is the transcript's own concern.
- Nothing else changes in the transcription plugin. Its `db.write` keeps `correction_rules`
  and `word_flags` for these calls.

### 2. Rules from fix runs and the rules screen

- A rule made by **Also fix future transcripts** (62.09) applies here to every new transcript
  in its scope: `auto_apply` writes edits, `suggest` writes flags.
- The `rules` screen's **Apply to existing transcripts** starts a fix run (62.09) from the
  rule's wrong and right text, its mode and its library. A global rule starts one run per
  library, and only an admin may start it.
- When review is turned on again, the `runs` screen offers **Apply rules to transcripts made
  while Review & correct was off**. It starts one run per enabled `auto_apply` rule,
  restricted to transcripts created after the component's last change to off (the time of the
  `audit_log` row the components service wrote for that change, category `components`).

### 3. Events

No event is added or changed. The canonical list is `shared/plugins/events.toml`.

## Acceptance criteria

- **Given** an `auto_apply` rule and review on, **when** a video is transcribed, **then** the
  saved transcript holds the right word and the rule's `hits` grew, as today.
- **Given** review off, **when** 30 videos are transcribed, **then** no rule is applied and
  no flag is written; **when** it is turned on and the offered runs are started, **then**
  those 30 get the fixes.
- **Given** a second listen with review on, **then** rules apply to the new transcript.

## Test plan

- Python: `apply_correction_rules` with `review_on` true and false, through `transcribe` and
  `second_listen`.
- The transcription plugin's parity proof with rules on and off.
