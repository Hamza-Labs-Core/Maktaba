---
schema: 1
kind: pr
pr: 2128
title: TinyASR as a witness where Whisper and Cohere disagree
date: 2026-12-31
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
agent: claude-code
---

## What happened
- While `tv.maktaba.tinyasr` is on, the second listen asks TinyASR about disputed stretches and
  Whisper's pauses that Cohere did not hear the same twice. Where the two agree Cohere's words are
  used; TinyASR's own never are. Off, missing, failing or stuck: the output of before.
- No version or fingerprint change, and no new sandbox grant (`second_listen` shares the runner).
- Ear-checked debate: 48 to 37 wrong words of 187 stored, 53 to 42 fresh, all in one clip. Clear:
  19 of 511 both ways. Six noisy recordings kept aside, with pauses made by hiding Whisper's text:
  1,201 to 1,169 of 2,721, none worse. About 3 s more on a noisy half hour.

## What we learned
- Where Cohere and TinyASR agree neither is better (653 and 684 wrong of 1,268, Whisper 1,015);
  where they do not, TinyASR alone was wrong on 295 of 357 words. Its use is as a vote.
- An engine agreeing with itself proves nothing: TinyASR does so at 0.9 on French.
- Two models that both hear recitation agree on it too. The first version let in a three-word
  misheard verse, found only by hiding nearly all of Whisper's text, so that nothing said
  "recitation" nearby. The share of words in two-word runs of the Quran tells it from speech
  (median 0.89 and 0.06), also when no four words in a row are right.
- `transcripts.language` is what Whisper was told to write; `detected_language` is what it heard.
  A check for a foreign file must read the second.
- A guard can hide another in a test: use a text that only the guard under test refuses.

## Keep doing
- Test on public read speech with a script (FLEURS) plus noise, tuning on some recordings and
  keeping others aside, and hide parts of the first pass to make pauses with a known answer.
- Give a program that is asked while a GPU turn is held its own short time limit.

## Open
- The gain on real noisy speech rests on one recording and one listener; text put into pauses was
  not checked by ear.
- Not run inside the real sandbox, on Windows or on Linux.
- Cohere heard twice, without the witness, let one text in out of 544 windows of recitation when
  nothing of Whisper's was near.
