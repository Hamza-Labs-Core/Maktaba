---
schema: 1
kind: pr
pr: 2058
title: "Home asked for the current queue without end, because a default prop was a new function at every draw"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- With a queue used in the last day, the web Home page asked `GET /api/me/play-queues/current`
  about 20 times a second, until the server answered 429. It was seen in a home's log while
  looking for something else; nothing on the page looked wrong.
- `ContinueQueue`'s default `now` was written in the parameter list, so each draw made a new
  function. The effect depends on it, so each answer drew the row and ran the effect again. The
  default is now one function outside the component (abfd7a0f5).

## What we learned
- **The existing tests all passed their own `now`, so none ran the default.** The new test draws
  the row with its default clock and counts the requests.
