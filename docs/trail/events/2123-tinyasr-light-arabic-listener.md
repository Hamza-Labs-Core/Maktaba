---
schema: 1
kind: pr
pr: 2123
title: Light Arabic transcription with TinyASR, a plugin with no stage
date: 2026-12-30
session: 87c2527a-f021-4cc5-b01f-d86fe09a81dc
agent: claude-code
---

## What happened
- `tv.maktaba.tinyasr` (story 54.55), off by default: `transcribe` may hear Arabic with TinyASR, a
  program with its models in the pack `tool.tinyasr`. No stage, migration or fingerprint change, so
  turning it on queues nothing. Other languages, unsure files and failures go to Whisper.
- 30 clips of real Arabic, 698 words checked by ear: Whisper base 472 wrong, small 355, turbo 171,
  TinyASR 52. The references came from turbo, TinyASR and the second listen, not from base or small.
- The pack is built for four platforms on one Linux runner with zig and heard on each: 30 s of
  speech in about 1 s on CI's Linux and macOS runners.
- Review found that the program sat in the `models` area, which the transcription runner may
  write: it could have changed what it runs. `models.write` now leaves every pack out.

## What we learned
- An area in `files.write` with a program in it is both writable and executable. Check that no
  `Policy.exec` entry lies under a `Policy.write` one when a pack gains a program.
- A runner restarts only when the areas digest changes. The path of a pack's home does not change
  on an update; the version folder does, and a reinstall of the same version only changes the inode.
- A component with no row is on for the older components. A new one that changes who does the work
  needs its own rule (`tinyasr_on`: no row is off), and API tests with an unseeded database see it on.
- On a home with no GPU the `gpu` pool still opens many `transcribe` jobs: an engine that runs as a
  process needs its own limit, and threads apart from the default executor that file reads use.
- macOS: the linker's UUID covers debug entries that hold the build folder's path, even in a
  stripped program. `-Wl,-S` at link time makes the bytes the same from any folder.
- The wiki generator cuts a long story's English, so an edit near the end changes no hash and
  `--ar-todo` stays empty: update that Arabic by hand.

## Keep doing
- Build a pack twice, in two folders with names of different lengths, before calling it reproducible.

## Open
- Using the engine where Whisper and the second listen disagree, or Whisper heard nothing
  (`maktaba_pipeline.stt.tinyasr.hear` is ready, not wired) comes next, on top of #2122.
- The program was not run inside the Windows sandbox.
- The models and the library's source have no mirror: a release needs both hosts up.
