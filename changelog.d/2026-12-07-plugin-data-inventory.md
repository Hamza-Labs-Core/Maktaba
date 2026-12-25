### Added

- **See what a plugin keeps, and delete any of it once you know exactly what it is.** Settings →
  Plugins → a plugin → **Data** lists each kind of data the plugin keeps: its tables with their
  rows and size shown as "about" (estimates, so the page stays fast on a large library),
  examples and groups, and the plugin's action records. Deleting is a separate choice: **Count
  exactly** counts the chosen items in the background, the confirm dialog lists the exact rows
  per table, and items over 10,000 rows ask for their name to be typed. The deletion then runs
  in the queue in small batches with its progress shown, can be cancelled, resumes where it
  stopped after a restart, and writes one audit record that cannot be deleted. The page works
  with the plugin on, off or removed. `GET /api/plugins/{id}/data` and
  `/api/plugins/{id}/data/deletions` serve it. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
