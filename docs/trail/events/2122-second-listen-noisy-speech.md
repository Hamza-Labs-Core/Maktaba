---
schema: 1
kind: pr
pr: 2122
title: The second listen decides who is right on noisy speech, and hears Whisper's gaps
date: 2026-12-30
session: 9053b627-e4df-436e-9cd1-64bc6582aaff
agent: claude-code
---

## What happened
- Where Whisper and Cohere shared under half their words, `refine()` always kept Whisper's, and
  where Whisper wrote nothing Cohere was never asked. On a noisy debate 27 of 67 stretches lost
  good text, and 193 words over 117 s had no subtitle.
- `choose()` (`stt/refine.py`) now decides: Cohere hears the stretch again cut in two, and is
  believed when it hears the same twice, on speech, away from recitation, with plausible text.
  Whisper's silences of 4 s or more go through the same test.
- Debate from a stored first pass: 61 to 48 wrong words of 187 in the checked clips (mostly one
  clip), 80 words over 35 s still silent. With a fresh first pass: 55 to 51. Clear speech:
  21 of 511 before and after. Recitation, music and silence: the same output as before.
- No stage version or fingerprint changed, so no transcript already made is queued again.

## What we learned
- Agreement between two hearings of one model is not proof alone: over recitation Cohere writes
  one stock credit whatever the cut. This showed only after more reciters were added to the test.
- Whisper's confidence says nothing here: credits it makes up over silence score about 0.9.
- Whisper's word times can be wrong while its words are right, so a "pause" can hold words that
  are already written: compare new text with the words on both sides before putting it in.
- A sentence's own start and end can be wider than its words, and a "..." sentence can lie over
  speech. Random transcripts with a fake recogniser and detector found both kinds of overlap.
- The word review skips the words of a sentence whose `no_speech_prob` is above 0.6, so a high
  value on uncertain text hides it from the reviewer.
- The live Mac environment has the `silero-vad` package without `onnxruntime`, and Windows and
  Linux have faster-whisper's own Silero, another version. `stt/vad.py` runs the first with NumPy.
- A change made to pass one guard's test can hide another's: rerun the whole mutation list after
  each fix, since several guards had stopped being the only reason a test failed.

## Keep doing
- Test a rule that lets text in on what must stay out (recitation, music, silence), with some
  recordings kept aside until the thresholds are set.
- Have the same reviewer re-check the fixes: the second pass found that the first fix for
  duplicates dropped new words before a common phrase.

## Open
- Text put into pauses was compared with a third recogniser, not checked by ear.
- The faster-whisper detector was tested with fakes only, and CI has no Silero weights, so the
  NumPy and ONNX comparison is skipped there.
- With Whisper's times badly wrong on both sides of a pause, some words can still be written
  twice; new words right before a set phrase at the start of a pause can be lost.
- Recitation in a real noisy recording was not tested, only added noise and echo.
