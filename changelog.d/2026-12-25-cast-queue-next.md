### Fixed

- **A video that ended on a Google Cast TV does not start again.** When the next one in the
  queue could not be loaded, the TV could play the one that had just ended again some time later.
- **Cancelling a scan works while it waits for files still being copied.** It stopped only after
  the wait, and with few new files it added them first.
