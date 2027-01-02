---
schema: 1
kind: pr
pr: 2137
title: Channel guide programmes link to video, series and library across web and player apps
date: 2027-01-02
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
agent: antigravity
---

## What happened
Added batched `video_id`, `series_id`, `library_id`, and `library_name` lookup (`api/internal/handlers/guide/links.go`) across all three Live TV guide routes, filtered by library ACL and parental video rules (never populated for filler or restricted programmes, failing open without links on lookup errors). Wired Open video / Open series / Open library actions into the web guide modal (plus an airing-cell info trigger for visible slots >= 10 min), Desktop Player `ProgrammeDialog.kt`, Android Player, Apple Player, and Apple TV programme sheets, along with EN/AR strings, help pages, `maktaba.dev`, and changelog pair.

## What we learned
- Sending `video_id` on guide items also fixed "Watch from beginning" in the web live player (`LPL-23`), which had never appeared because the API previously omitted `video_id`.
- `affected-tests` flags `apps/tv/tvos/MaktabaTVUITests/TVLiveUITests.swift` whenever `LiveGuide.swift` changes; when tvOS UI tests cannot run locally and unit coverage lives in `MaktabaKit/LiveTests.swift`, document that with a `No-Test-Change:` trailer.

## Keep doing
- Batch guide programme metadata lookups in a single query and redact fields per library ACL + parental policy on the server rather than trusting clients.
