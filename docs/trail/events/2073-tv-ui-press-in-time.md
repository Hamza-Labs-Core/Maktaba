---
schema: 1
kind: pr
pr: 2073
title: "A TV UI test presses the player's buttons before the controls hide"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- `testBackBeforeTheStreamsStartOpensItThere` failed on #2067 on a busy Mac: it went on asking for the
  focus after it had it, and the controls hid before the press. The loop now stops at the first yes.

## What we learned
- **The player's controls hide by their own clock while a test asks for the focus**, about a third of a
  second a query. Ask as few times as possible before a press. The screen recording showed it; the
  log did not.
