---
schema: 1
kind: pr
pr: 1994
title: "The December backlog: damaged files, scans by themselves, pausing a transcription, sites search engines can read"
date: 2026-12-25
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
prs: [1962, 1985, 1986, 1987, 1988, 1989, 1990, 1991, 1992, 1993, 1995, 2004, 2005, 2018, 2019, 2021, 2022]
---

## What happened
- Work that had waited was finished and merged, one pull request each: the sites' new artwork
  (#1962), a community plugin to rehearse the store with (#1985), two crashes of the Google Cast
  SDK (#1986), the Cast receiver's live check (#1987), pausing and cancelling a transcription
  (#1988), the store's pages for search engines (#1989), damaged files found and listed (#1990), a
  TV approval that draws its only home chosen (#1991), push to one's own devices only (#1992),
  libraries that look for new files by themselves (#1993), Dependabot's settings (#1995), and text
  about an OpenAI key that did nothing (#1994).
- The desktop branches of story 13 (#1588, #1630, #1632, #1634, #1636, #1639, #1644, #1648) had
  sat open for weeks. Each was brought up to main and reviewed again. The merge itself made new
  faults: main had since gained a step that clears the web caches after an update, and the
  branches' windows were built without waiting for it.

## What we learned
- Dependabot refuses YAML anchors and aliases in `dependabot.yml`, and says so only on a check of
  pull requests that touch it. No grouped update had ever run.
- Several of these were features with no caller: the integrity check, the scan interval, the
  pause request, the push to devices. The code and its unit tests existed, and nothing reached
  them. Look for the caller before calling a story done.
- A new window in the desktop app must wait for the web-cache clear (`webcache::wait_cleared`, on a
  thread of its own, never the main one: the clear needs it). `tests/commands_contract.rs` holds
  every window maker to it.
- Lighthouse's `image-delivery-insight` can fail in two of three runs on an unchanged page. Run it
  again before changing the page.
- An old branch adds words (stages, steps) that newer checks require in every app. `app_words.py`
  lists what is missing.
- The reviewer's provider refuses a fifth review at the same time (429), and has a limit for each
  five hours.
- Dependabot opens an update on a version with open advisories (wasmtime 52.0.0): the CVE gate
  stops it, and the fix is the next patch by hand, with the Rust version it needs.
- A version written a second time in the code goes stale unnoticed (the plugin host said wasmtime
  50.0.3 two releases long). A test now holds it to `Cargo.toml`.
- Google's Cast receiver says `MEDIA_FINISHED` of a stopped or replaced item too: read
  `endedReason`. A fake that is kinder than the SDK hides this; the fake's `load()` now rejects.
- A checkout can hang without a byte until the job's own limit. Git's low-speed limit ends it, and
  the checkout action tries again.
- An Apple TV simulator can take 19 minutes to boot on a CI Mac: the job's limit must hold that.

## Keep doing
- Read an old branch against what main gained since, not only for conflicts.
