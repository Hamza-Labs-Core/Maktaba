---
schema: 1
kind: pr
pr: 2070
title: "The Windows and Linux Player got the subtitle font with vowel marks"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- libmpv drops the class that marks the Quran. While the font is chosen, the Player reads the home's
  Arabic subtitle itself and draws it as its own captions; if it cannot, mpv draws it in the usual font.

## What we learned
- **A WebVTT reader of our own must fail closed.** Read a cue's lines as the home does: stop at the next
  `-->`, strip tags over the whole cue, and count a tag that never closes as the Quran.
- With two cues on screen, one of the Quran keeps both in the usual font.

## Open
- Not tried on a real Windows or Linux computer.
