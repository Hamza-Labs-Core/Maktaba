---
schema: 1
kind: pr
pr: 2072
title: "Quran verses in subtitles are shown in the Quran's own text"
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- `quranmark.Text` in the streaming service replaces a recognised verse's words with the same words
  of Tanzil's Simple text, vowel marks included. The stored transcript does not change.
- Seven review rounds; the first six each found a case that showed a wrong mark. The last scan cut
  the whole text into 539,100 passages and none failed.
- CI's unit tier then refused the tests: too slow under `-race`. The unit tier now samples the text
  and the integration tier scans more of it; `QURANMARK_SCAN=all` runs every passage.

## What we learned
- **Match letters exactly and never guess.** A word that two verses vowel differently stays as it was
  said, and so does a short verse with no quotation around it.
- **Scan the whole text instead of thinking of cases.** Cutting every verse at every place found what
  review by example kept missing.
- A cue's end cuts a verse anywhere, so the words at the edge need the cue before or after to be sure.
- **The unit tier's hard cap is 1.2 s a test.** An exhaustive scan belongs behind the `integration`
  build tag from the start.
- `TestPGTimeStopStoresThePosition` fails when it runs across 04:00 UTC, when the family's day turns
  over and the used-up limit is new again. It is not a defect in the change under test.

## Open
- Not looked at on a real video yet.
