### Added

- **Stratified Arabic eval-set sampler and WER/CER scorer.** Added `maktaba-pipeline ml eval-sample`
  (read-only by default with bounded two-pass DB sampling, cross-video voiceprint/channel/library
  holdout units, and opt-in `--persist`) and `maktaba-pipeline ml eval-asr` for strict and
  Arabic-normalized WER/CER evaluation and baseline-vs-candidate diffs.
