# Story 54.55 — A plugin with a speech engine: light Arabic transcription

> Epic 54 · Phase 5 · Depends on: 54.30, 54.44, Epic 51 (51.15) · Built

## Why

A small home server without a graphics card falls back to Whisper small or base, which get about half and two thirds of the words of real Arabic lectures wrong. TinyASR is a 46 MB Arabic model that runs on the processor and gets far fewer wrong. A home should be able to choose it, as a plugin, and nothing should change for a home that does not.

## Description

- `tv.maktaba.tinyasr` is a first-party plugin with no stage: its manifest says `[trusted] speech = "tinyasr"`, and the `transcribe` stage of `tv.maktaba.transcription` uses that engine. A manifest with neither a stage nor a speech engine is still refused.
- Its component, `transcription.tinyasr`, is in no bundle and is off until an admin turns it on. It needs `transcription` and the pack `tool.tinyasr`, which holds the program, its three models and their licences for macOS (arm64), Windows (x64) and Linux (x64, arm64).
- Arabic only. It hears a file when the transcription language is Arabic, the audio track is not marked as another language, and the sound itself is surely Arabic. Every other file, and a file it fails on, goes to Whisper as before.
- `rules.tinyasr.use` says which machines use it: `small` (the default), where Whisper is tiny, base or small; `all`, every machine that has it.
- Turning it on or off, or changing the setting, queues nothing and changes no transcript already made. The stage's version and input fingerprint do not change.
- A transcript records it as its engine (`tinyasr`) and names the model and its commit.
- It is also a third listener inside `second_listen`, on any machine that has both. Where Whisper and Cohere barely agree, or Whisper wrote nothing for four seconds or more, and Cohere does not hear the same again, TinyASR hears that stretch: if it heard what Cohere heard, Cohere's words are used. Its own words are never used there. Off, not installed or failing, the output is what it was without it.

## Tests

- A home with no row for the component, or with it off, transcribes with Whisper; turned on, the same file is transcribed by TinyASR and the transcript says so.
- Turning it on and changing the setting leaves the input fingerprint and the active transcript as they were.
- A file in another language, an unsure one and one the program fails on are transcribed by Whisper.
- Cancelling or pausing a job ends the program.
- The second listen's output is the same with the plugin off, without the pack, and when the program fails or hangs; on, a stretch it confirms takes Cohere's words, and one it does not keeps Whisper's. Recitation, a verse in either text and too few shared words confirm nothing.
- The API refuses the switch and the setting to anyone but an admin.
- CI builds the four packs on one Linux runner and hears a public-domain clip with each on its own platform.

## As built

- **A program, not a binding.** `native/tinyasr` is a small Rust program around the TinyASR library at a pinned commit. The library ends the process on a fault of its own; as a child process that ends one file's hearing, not the worker. It reads sound on its standard input and writes a JSON line for each group of words, and a second kind of request asks which language is spoken. `maktaba_pipeline.stt.tinyasr` runs it.
- **One pack, built on one runner.** `tools/release/packs/recipes/tool.tinyasr.sh` builds the program for the four platforms with a pinned Rust and a pinned zig as the linker, and downloads the models from a pinned commit of the model repository. Each model is checked as downloaded and as unpacked.
- **The switch travels in the job's frame.** The worker reads the component's row and sends `tinyasr_on` to the runner, as it does for the review switch. No row means off.
- **Which language.** Three places of one minute are asked: the start, a third and two thirds in. The file is heard when Arabic is sure in more of them than other languages are; anything else means Whisper.
- **The sandbox.** The transcription runner may run the pack's program and read the pack's folder, never write it, and no program of that name elsewhere. The runner starts again when the pack is installed, updated or replaced.
- **How many at once.** A process hears one file at a time, or two on a machine with sixteen processors or more; the others wait, and can be cancelled while they do. A paused file starts again from its beginning.
- **One machine.** A machine's own switch goes before the home's.
- **Confidence.** The engine gives no probabilities, so a segment's confidence is stored as unknown (null), not as a number.
- **What was measured.** 30 clips of real Arabic speech, 698 words, each checked by ear, each heard with the 15 seconds before and after it: Whisper base got 472 words wrong (68%), Whisper small 355 (51%), Whisper turbo 171 (24%) and TinyASR 52 (7%). The reference words were chosen by ear among what turbo, TinyASR and the second listen wrote, so words only base or small had right could be missed.
- **A witness, not a third text.** Over 33 disputed stretches of noisy test speech with a known script (1,268 words) kept for choosing the rule, Cohere's words were wrong 653 times where the two agreed on three words in ten or more, TinyASR's 684 and Whisper's 1,015: neither is better, so Cohere's stay. In the ten stretches of all the noisy test speech where they shared less, TinyASR alone got 295 of 357 words wrong and Whisper 318, and it repeats itself on French as surely as on Arabic, so its text alone is not taken. It is asked only what Cohere did not confirm itself, which on clear recordings is nothing.
- **What the third listener changed.** In the 30 clips, noisy debate: 48 wrong words of 187 to 37 from a stored first pass, 53 to 42 from a fresh one, all of it in one clip; clear speech 19 of 511 before and after. In six noisy recordings kept aside, with parts of Whisper's text hidden, 1,201 wrong words of 2,721 to 1,169, and none got worse. It let nothing in over music, noise, silence or foreign speech, or in 544 windows of recitation by 14 reciters. It took about 3 seconds more on a noisy half hour.
- **Recitation.** TinyASR hears recitation, as Cohere can, so their agreement there says nothing. It confirms a text only with four words the same and no verse in either, nor one half right: more than a third of the words, two by two, in the order of the Quran. It is not asked where Cohere's second hearing takes Whisper's side, or where the file was heard to be in another language.
- **Licences.** The library's code at the pinned commit and the Arabic model are Apache 2.0, the voice detector is Silero VAD (MIT), and the language identifier is made from OpenAI's Whisper tiny (MIT). The pack carries each text and a notice.
