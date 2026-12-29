---
schema: 1
kind: pr
pr: 2105
title: A TV channel far behind the clock rejoins the schedule
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- On 27 December 2026 one person opened five more channels within 70 s, and the hot standby copied each: about 12 encodes at once, some of 4K sources. Three live stations ran at 0.57 to 0.71x and fell 43 to 90 s behind. This closes that open item of #2103.
- A station rejoined the schedule only between blocks, so it would have stayed behind until its program ended. A file block over 15 s behind and still losing ground now ends and is planned again at now, at most once a minute.
- The standby gives up its warm channels while a live station is over 2 s behind and below 0.85x, and for a minute after.
- Four review rounds followed the first version. Three of them found a new high-severity problem in how a slot tells a stale standby request from a good one.

## What we learned

- Refusing requests by epoch strands a slot whenever the front door's epoch falls behind: a missed probe, a role save that failed, a restart. Marking the one dangerous request (`yield: true`), which a live slot ignores, needs no agreement on epochs.
- ffmpeg's HLS muxer gives the segment open at a timeline jump the whole gap as its length (1.4 s listed as 42 s) and lists no discontinuity. A jump over 10 s needs a fresh muxer.
- A replaced muxer's segments may still be listed by the front door's stitched playlist for up to 90 s.
- `time.Time` values rounded or aligned lose their monotonic clock, so a difference with them follows clock steps.
- `media-e2e` runs only the tests it names. A real-ffmpeg test that skips under `-short` runs nowhere until it is listed there, and that job has ffmpeg 4.4.

## Keep doing

- When each fix of a rule brings a new hole in the same rule, remove the rule and mark the dangerous case instead.

## Open

- Not yet seen on a live TV or in a real player.
- Two muxer deaths within 90 s, with a player that hardly polls, can still leave deleted segments listed.
- A standby that is itself the cause of the load comes back after a minute and yields again, with no growing delay.
- `media-e2e` has little time left under its limit.
