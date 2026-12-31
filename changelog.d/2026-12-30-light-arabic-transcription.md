### Added

- **Light Arabic transcription, for a server without a graphics card.** A new plugin of Maktaba's
  that writes down Arabic speech with TinyASR, a small model that runs on the processor. On 30
  clips of real Arabic speech it got 7% of the words wrong, where Whisper small got 51% and base
  68%. It is off until an administrator turns it on under Plugins, videos in other languages stay
  with Whisper, and transcripts already made stay as they are.
- **For plugin developers: a plugin of Maktaba's may have no stage** when its manifest names a
  speech engine for transcription (`[trusted] speech`). Any other plugin still needs a stage.
