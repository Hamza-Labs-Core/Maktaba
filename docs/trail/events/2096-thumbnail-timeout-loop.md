---
schema: 1
kind: pr
pr: 2096
title: Thumbnails that ran out of time ran again for hours
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- On a Mac server, 787 thumbnail runs on 184 videos took ten minutes or more each and gave nothing, about 132 hours of job time. The preview sheet read the whole file over a busy network share. The runner's sandbox then refused to stop the ffmpeg, so a timeout was recorded as `sandbox_refused` and tried again.
- A large file's sheet is now made by one seek per picture. A runner may stop the tools it started, hears the worker's cancel for the whole job, and stops its tools with the job.

## What we learned

- Seatbelt's `(allow signal (target self))` does not cover a process's own children: `kill` gives `EPERM`. `(target children)` does, and still no other process.
- `sandbox_refused` is decided from any `EPERM` in the exception's chain, so a refusal while cleaning up hides the real failure. Read the log's first exception, not the status.
- The runner read the worker's `cancel` only while the job asked a question. A test that cancels the inner function passes and says nothing about that path.
- `proc.communicate()` leaves the tool running when its caller is cancelled. `maktaba_pipeline.child.stopped_after` ends it.
- ffmpeg 4.4 reads a `%` in an output image's path as a pattern, writes elsewhere and exits 0. `-update 1` takes the name as written.
- Landlock ABI 1 refuses a move between two folders, both writable or not: stage a file beside its destination.

## Keep doing

- Give a test a hostile folder name. The `%` one found the ffmpeg 4.4 fault, which newer versions do not show.

## Open

- The new sheet was timed on a local file only, not on the network share. Check that the 184 videos get their pictures once a server runs the release with this change.
