---
schema: 1
kind: pr
pr: 1914
title: "Maktaba Remote's demo screenshots, as its Google Play phone shots"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- Merge b2800d231. A Roborazzi `DemoScreenshotTest` for the Remote (`w411dp-h822dp-xxhdpi`) draws the queue, attention and machines screens in English and Arabic. render.sh turns them into `apps/play-store/remote/images/{en-US,ar}/phone-1..3.jpg`, and `sources.json` guards them.
- The play-listing push run after the merge (49730704789) committed 2 changes for the Remote: 3 phone screenshots each for `en-US` and `ar`, where Play had none. The Player and TV had nothing to change.
- `health_oldest` gained a leading ` `, the escape that keeps a leading space in an Android string resource.

## What we learned
- The machines screen first drew "Loading…" under Processes on CI and was ready locally, so `machinesEnglish`/`machinesArabic` failed only on CI. The test now waits with `compose.settledUntil { showing(home) && showing(first machine) && !showing(loading) }`. A demo shot that waits for its data needs the loading text's absence in its wait, not only the data's presence.
