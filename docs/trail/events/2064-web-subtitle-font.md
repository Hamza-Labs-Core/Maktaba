---
schema: 1
kind: pr
pr: 2064
title: "The web player and the big screen got a subtitle font that adds vowel marks, never to the Quran's lines"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- **Subtitle font → With vowel marks (automatic)** is in the web player and the big screen, off by
  default. `tools/fonts/bake_tashkeel.py` bakes the font from Tashkeel Kitab: `::cue` can choose
  neither a stylistic set nor the marks' colour.
- The font guesses the marks, so it must not touch a verse. The streaming service puts Quran cues in
  `<c.quran>`: always in HLS, and with `?quran=1` in the subtitle files. The session answer's
  `quran_marked` says it does; without it the font is not offered.

## What we learned
- **Firefox has no `::cue(.class)`.** A style that must skip some cues cannot be used there, so the
  font is neither offered nor used in it.
- **A font that adds marks is a guess about the text.** Offer it only where the Quran's lines are
  known, and fail closed where they are not.
- The transcript can get a verse wrong enough to have no four words in a row, and then it is not
  recognised.
