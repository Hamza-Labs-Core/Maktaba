### Fixed

- **Pausing or cancelling a transcription stops it.** A running transcription now stops within
  seconds (one still reading its file stops once it has read it), and a paused one goes on from where it stopped once you resume it. A paused job no
  longer goes back in the queue by itself, not even after a restart, and a job cancelled while it
  waits ends at once.
- **A crashed worker's jobs are picked up again on a SQLite home.** They stayed marked as running
  for good; another worker now goes on with them, as on a PostgreSQL home.
