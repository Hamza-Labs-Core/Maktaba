---
schema: 1
kind: pr
pr: 2136
title: Live TV channel library, manual video, collection and filter sources
date: 2027-01-02
session: b75899be-ea05-491c-8a6d-cc5b8e70ff26
agent: antigravity
---

## What happened
Added channel-level library selection (`PATCH /api/channels/{id}` now updates or clears `library_id`), ordered manual video lineups, collection sources, smart filters (library, speaker, language, topic, duration), and newest-first Marathon ordering across the Go API, Python channel scheduler, both first-party Live TV plugins (`livetv` and `livetv-slots`), and the web channel editor (English and Arabic). Also fixed localized neutral sample text in the channel strip preview.

## What we learned
- `SqlRepo.resolve_content` previously ignored `mode_config.series_id` and `mode_config.source`, falling back to the whole library on Marathon channels; updating it alongside the `livetv` and `livetv-slots` plugin SQL queries (`statements.toml` and `firstparty.json`) keeps the in-process and plugin paths aligned.
- Supporting new channel source types inside `mode_config` and existing `channels.library_id` avoided widening the `channels.mode` CHECK constraint and rebuilding the table on SQLite.
- Changing i18n strings in `web/src/i18n/en.json` requires updating any test constants that echoed the removed strings, otherwise `affected-tests` flags them as stale.
