---
schema: 1
kind: pr
pr: 2067
title: "The Apple apps got the subtitle font with vowel marks, and a subtitle size that works"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- The font of #2064 is on iPhone, iPad, the Mac and Apple TV. `SubtitleStyle` sets
  `AVPlayerItem.textStyleRules`: the font for every cue, then a `.quran` rule that keeps the marked
  cues in the usual font. It is used only when the session says `quran_marked`.
- The Player's **Subtitle size** was kept and shown, and the player never read it. It does now.
- Apple TV's Theme could not be picked; it has a page of its own now.

## What we learned
- **AVPlayer's text style rules accept a registered WOFF2 font**, so the web's file serves both.
- **On tvOS 27 a `Picker` in a Form opens an empty page.** Give the choice its own page.
- CI's Mac app tests are a fixed list: a new test class runs there only once it is added.

## Open
- Not looked at on a physical Apple TV or over AirPlay.
