### Added

- **See what every plugin uses.** Settings → Plugins → **Resource use** lists every program with its
  processor, graphics and memory use and the models it has loaded, the database and the language model
  included. Each plugin says whether someone waits on it or it works in the background, what its queue
  is doing, and its share of the database's work. Graphics use is measured on Macs and NVIDIA cards.

### Changed

- **Idle plugins give their memory back sooner.** A background plugin with nothing to do for two
  minutes unloads its models: speech models (ten minutes before, and never on NVIDIA cards) and the
  search index's. What someone waits on, such as search, stays ready.
- **A program's memory and processor use now include the programs it started** and that
  run when it is measured, such as the language model's own. The database's memory is no longer counted several times.
