### Fixed

- **A TV channel that has just started catches up with the clock.** Its first program stayed behind
  the guide, often by one or two seconds, for as long as its file had taken to open. That delay could
  also fail the check of a TV change ("Position against the clock") on a home with a busy network share,
  and hold the TV on an older version.
