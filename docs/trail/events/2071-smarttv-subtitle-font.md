---
schema: 1
kind: pr
pr: 2071
title: "The Samsung and LG apps got the subtitle font with vowel marks"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- A new bridge message, `maktaba:subtitleFont {marks}`, is listed in the launcher's hello, so the
  setting stays hidden with an older launcher. Every `play` starts without it.

## What we learned
- **Subtitle ids repeat across videos.** A late download for the last video can land on this one, so each
  request takes a turn number and an old turn's answer is dropped.
- Roku draws one glyph per letter, so it cannot have this font.

## Open
- Not tried on a real Samsung or LG TV.
