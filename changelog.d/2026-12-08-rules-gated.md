### Changed

- **Correction rules follow Review & correct.** New transcripts get the correction rules only
  while Review & correct is on at the home. While it is off, no rule is applied and each new
  transcript is remembered. When it is on again, the Fix runs page offers to apply the
  automatic rules to those transcripts, library by library; transcripts no automatic rule
  covers are let go. The Rules page gains Apply to existing transcripts, which fixes the
  transcripts a rule covers as a fix run you can undo. Both need a Postgres home. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
