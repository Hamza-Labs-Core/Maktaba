### Added

- **System health warns before a disk fills.** The page now shows the free space of the disk
  with Maktaba's data and of the startup disk, where the operating system keeps its swap. When
  either runs low or full, it says why that matters (the database stops writing; the Mac runs
  out of memory and the database can crash) and what to clear.

### Changed

- **The database's memory makes room for the machine's other heavy work.** On a strong
  machine, the bundled database's cache is now a quarter of the memory left after the language
  model, the speech workers and the search index's worker, instead of a quarter of all of it.
  A 96 GB Mac running all of them gives it 20.6 GB instead of 24 GB.
