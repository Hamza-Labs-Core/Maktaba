# Story 62.14 — tv.maktaba.transcription declares its data inventory

> Epic 62 · Phase 4 · Depends on: 62.05

## Why

Transcripts, their segments and their edit history belong to the transcription plugin, not
to review. A user who wants to see or delete them needs the same itemised view. Today the
plugin's removal says only that what it wrote stays
(`plugins.remove.maktaba_keep`, `web/src/i18n/en.json:8086`).

## Description

`plugins/first-party/transcription/manifest.toml` (its `db.write` is at line 21) gains
`owns` and `[[trusted.data]]` for the tables only it writes; `videos` and `audio_tracks`
are shared and stay out of `owns`:

| Category | Tables or files | On delete |
|---|---|---|
| Transcripts (groups per library) | `transcripts`, `transcript_segments` | the videos are no longer searchable by what is said, the subtitles made from them are named in the preview with the subtitles plugin's own count, and the videos are queued to be transcribed again only if the user ticks "transcribe again" |
| Edit history | `transcript_edits` | the corrected words stay in the transcripts, but they can no longer be undone, and a new transcription of the video does not carry them over |
| Second-listen attempts | `relisten_attempts` | only the record of what the second listen heard |
| Audio cache | `audio_cache` and the `data.cache` area | the extracted audio is made again when needed |
| Resume points | `transcribe_checkpoints` | a transcription that was stopped starts again from the beginning |

`also` across plugins is not allowed (README §6.1); a category whose deletion affects
another plugin's data says so in its `on_delete` sentence, and the preview shows that
plugin's count read through its own declared count statement.

## Acceptance criteria

- **Given** a library's transcripts deleted, **then** its videos have no active transcript,
  search no longer finds them by speech, and nothing else of other libraries changed.
- **Given** the edit history deleted, **then** the transcripts' text is unchanged.
- Every table the transcription plugin owns is in one category (load check).

## Test plan

- Go and Python: count and delete statements on Postgres and SQLite fixtures.
- Playwright: delete one library's audio cache and check the next extract rebuilds it.
