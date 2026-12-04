# Story 61.02 — Listen-and-Correct Studio (30 s segment clips, eval verification API & RTL workbench)

> Epic 61 · Phase 1 · Depends on: 61.01 · Gates: human verification of the initial 3–5 h eval set

## Why

Epic 52's `/review` page fixes isolated flagged words, and `WordPicker` on the video page edits word spans without synced audio. Building a high-quality human-verified Arabic evaluation set (3–5 hours) and correcting full lecture segments efficiently requires a continuous segment-by-segment Listen-and-Correct Studio where audio playback, RTL Arabic editing, saving, undo, and verification happen without touching the mouse.

## Description

### Streaming (`streaming/internal/handlers/clip.go`)
- Raise the clip duration ceiling for signed segment clips from 12 s to `30.0` s (`MaxClipSec = 30.0`) so full Whisper segments play without truncation, while keeping flag clips at their existing 12 s `ClipWindow` default in the API.

### API (`api/internal/handlers/review/`)
- `GET /api/videos/{id}/transcript/segments/{seq}/clip`: home-admin only; returns a signed `/stream/clip/{video_id}` URL covering the segment's `[start_sec, end_sec]` (or optional `?start=&end=` word-range query params clamped to `[0, 30]` s) on the transcript's own audio track.
- `GET /api/review/eval-sets`: lists `eval_sets` with total items, verified count, skipped count, pending count, and verified audio hours.
- `POST /api/review/eval-sets`: creates a draft eval set from explicit segment references or video IDs.
- `GET /api/review/eval-sets/{id}/items`: returns paginated `eval_items` joined with video title, current segment text, surrounding context (`before`, `after`), language, and writing direction (`rtl`/`ltr`).
- `POST /api/review/eval-sets/{id}/items/{itemId}/verify`: accepts `{action: "verify" | "skip", text?, before?}`. When `action == "verify"` and `text` differs from the segment's current text, applies a durable whole-segment edit inside the same transaction via `transcript.ApplyEdit` (keeping `transcript_edits`, `word_data`, `transcripts.revision`, `subtitle_gen`, and `index` completely in sync!), records `ref_text`, `verified_by`, `verified_at`, and `edit_count`, and returns `{status, edit_id, text}`.

### Web (`web/src/pages/review/Studio.tsx`)
- Route `/review/studio/:videoId` (correct any video segment by segment) and `/review/eval/:setId` (work through an eval set queue).
- Synced audio bar (`ClipPlayer` extended with 0.75× / 1× / 1.25× speed, loop toggle, ±0.5 s nudge, auto-play on segment advance).
- RTL-correct (`dir="rtl"` / `dir={direction}`, `lang={language}`, `<bdi>`) inline Arabic segment editor with original-vs-edited diff highlight and word-span selection.
- Physical `KeyboardEvent.code` shortcuts (safe under Arabic keyboard layouts; disabled while typing except `Ctrl/Cmd+Enter` to save & advance, `Tab`/`Alt+Space` to replay audio, and `Escape` to blur):
  - `Space`: play/pause; `Shift+Space`: 0.75× slow play; `KeyR`: replay; `KeyL`: toggle loop
  - `KeyJ` / `KeyK`: next / previous segment
  - `KeyE`: focus editor; `Enter` (outside editor) or `Ctrl/Cmd+Enter`: verify & advance
  - `KeyS`: skip; `KeyZ`: undo last edit (`POST /api/review/edits/{id}/undo`)
- Progress bar showing verified segments and verified audio minutes/hours.
- Complete English and Arabic translations (`web/src/i18n/en.json` and `ar.json`).

## Acceptance Criteria

- Streaming handler serves signed clips up to 30 s and rejects clips > 30 s with 400.
- Verifying a modified segment writes a durable `transcript_edits` row with user attribution, bumps `transcripts.revision`, and can be undone cleanly via `POST /api/review/edits/{id}/undo`.
- Verifying an unmodified segment marks `eval_items.status = 'verified'` with `ref_text = original_text` without creating a no-op edit row.
- Studio keyboard shortcuts work via `KeyboardEvent.code` in Arabic layouts and pass unit tests in `web/src/pages/review/Studio.test.tsx`.
