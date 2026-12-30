---
schema: 1
kind: pr
pr: 2113
title: Six unreliable failures that kept main red, fixed at their causes
date: 2026-12-30
session: ce8bbcb1-433f-42a6-9d8b-da0897f48ba1
agent: claude-code
---

## What happened

- Five runs of main in a row failed, each in a different test, and no release could be tagged.
- Two were bugs in the apps. Roku sent a call given to its Task early twice, so a launch deep link opened the player twice, and a Home already replaced took the remote's focus. The desktop player dropped a "file loaded" heard before `loadfile` returned, when mpv gives no entry ids.
- Three were tests that looked before the state they assert was there (Android TV, Android Player, tvOS).
- One was the runner: it lost its tvOS runtime under a booted simulator. The job now checks with `tools/apple/xcode.py usable` and makes one more simulator only when it is gone.

## What we learned

- OkHttp counts a call as running until its callback returns, a moment after the coroutine it resumed.
- On tvOS the transport bar hides by its own clock; presses against the end of its row use up that time, and Left or Right without the bar skips in the video.
- Roku's Task cannot lose its first calls in practice: the channel asks the home for its discovery first, on another Task, so `ApiTask` listens by then.

## Keep doing

- Prove a race by forcing the delay or the order on the old code, then run the fix under the same condition.

## Open

- Why the runner lost the tvOS runtime is not known. A loss in the middle of the tests still fails the job.
