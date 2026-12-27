---
schema: 1
kind: pr
pr: 2057
title: "The TV player got Back and Forward 10 seconds, and a video left for another page starts again"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- The TV video page's buttons were cut off by large text, the player had no Back or Forward
  button, and a video left for another page did not start again on return until Resume was pressed.
- A skip outside the running stream opens a new stream at the new time (`reopen(at:)` in
  `PlayerView.swift`). Review found races in it: a second skip while the first was opening, a
  parental refusal that came after the stream opened, a pause undone by the reopen, and a
  cancelled opening shown as an error. Each has a guard now, and the skip and refusal cases have
  a UI test.
- `testSkipButtons` flaked because the demo stream's timestamps restarted every 4 seconds.
  `MockHome` now shifts the MPEG-TS times so the stream goes on; it passed 10 of 10 after that.

## What we learned
- **AVPlayer keeps its rate across `replaceCurrentItem`.** A playing player stays at 1.0 and one
  paused during the change stays at 0.0, so the reopen must not call `play()` itself.
- **A cancelled request reaches the caller as a transport error.** Check `Task.isCancelled` before
  showing one.
- `PlayerSearchUITests.testFacetsNarrowCombineAndAreTakenOff` (iPhone) still sometimes "never went
  idle". It failed once here and passed on the re-run; this change does not touch Search.
