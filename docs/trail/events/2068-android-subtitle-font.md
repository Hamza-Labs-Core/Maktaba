---
schema: 1
kind: pr
pr: 2068
title: "The Android Player and TV apps got the subtitle font with vowel marks"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- `SubtitleMarksParser` reads `<c.quran>` before Media3 does and gives every other cue a voice that
  says it is speech; only those are drawn in the font.
- The permission to use the font is a tag on the `MediaItem`, so it goes with the stream.

## What we learned
- **Media3 drops a WebVTT class it does not know, but keeps voices.** Mark the cues that may have the
  font, not the ones that may not: a cue nobody looked at then keeps the usual one.
- **A file's own track can name the voice or font the app reserved.** Trust the mark only on the
  home's own subtitle.
- **A text and the permission that goes with it must be one value**, or the last stream's permission
  meets the next stream's text.
- Android reads no WOFF2, and its build tools unpack an asset named `.gz`: the font is `.ttfgz`.
- A gradle command piped to `tail` hides its failure; read the exit code itself.
- `gh pr create` does not join a GitHub stack, and `ci.yml` then does not run for the pull request.

## Open
- Not tried on a real phone or TV.
