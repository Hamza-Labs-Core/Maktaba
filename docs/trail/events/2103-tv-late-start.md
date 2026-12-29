---
schema: 1
kind: pr
pr: 2103
title: A TV channel that starts late catches up with the clock
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- TV change #143 was held: `channel.position` read -2.644 s, then -2.113 s on a retry. All 9 check runs since v0.3.153 went live had failed (changes #138 to #143), 8 of them on the probe channel among others.
- The first block of a station begins at now, and `-re` counts from when ffmpeg has opened the file. On a busy network share that is about 2 s, and nothing made it up while the block aired.
- A file block that begins at now may be read 4 s ahead (`-readrate_initial_burst`), and `paceTo` keeps the output on the clock. With a file 2.2 s slow to open, the output went from 2.8 s behind to within 0.1 s.

## What we learned

- A negative position is behind the clock.
- `-readrate_catchup` makes up a stall while reading, not the time before the input was open.
- A block read ahead ends before real time does, so how long ffmpeg ran no longer says the source was whole. The output's own length does (`playResult.minSpan`).
- The check was right. Raising its tolerance would have hidden the lag.

## Keep doing

- When a check holds every change for many releases, read the history of its values first: a steady offset is a bug, scattered ones are load.

## Open

- On 27 December 2026 around 19:05, two or three live channels fell 43 to 87 s behind while two TV slots ran at once.
- A source with no sound that is a few seconds short of its slot is not seen as short: the generated silence fills it.
- A station's byte queue has no hard limit when its muxer is stuck.
