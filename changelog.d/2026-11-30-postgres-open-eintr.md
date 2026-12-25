### Fixed

- **The Mac app's database no longer crashes when macOS interrupts a file open.** Under heavy
  memory or file pressure, macOS can interrupt the opening of a database file. PostgreSQL 18
  stopped the whole database when this happened to a write-ahead log file, and every page
  showed an error while it recovered. Maktaba.app now ships its PostgreSQL 18 server built
  with a fix that retries the interrupted open.
