### Added

- **Find Similar Everywhere and learned correction rules.** Admins can search exact, Arabic-folded,
  and fuzzy transcript occurrences across libraries at `/review/similar` using indexed candidate
  narrowing with keyset pagination, apply bulk fixes in chunked undoable batches with punctuation
  preservation, and manage scoped correction rules at `/review/rules` that automatically apply
  during transcript commit.
