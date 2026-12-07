### Added

- **Every plugin's data page, a third-party plugin's included.** Settings → Plugins → a plugin →
  **Data** now also lists what every plugin keeps: its stored data by kind and key, its files and
  their size (a file the library still uses is shown apart and kept), its suggestions, its
  changes to the library split into still revertible and changed since, its health records, its
  settings one by one with their values, and its grants. Each can be counted exactly and
  deleted on its own, as before; **Undo its changes** reverts every change no one touched since.
  A removed plugin that left data is listed under **Removed, data kept**.
  `GET /api/plugins/data-kept` lists them. See
  [docs/developers/plugins/installing.md](docs/developers/plugins/installing.md).

### Changed

- **Removing a plugin never deletes its data.** **Remove and clear what it wrote** is gone: Remove
  keeps everything the plugin stored and wrote, and the dialog links to the plugin's data page,
  where you see exactly what will be deleted first. `DELETE /api/plugins/{id}?purge=true`,
  `DELETE /api/components/{id}?purge=true` for a component a plugin implements, and
  `maktaba-server plugins remove --purge` now answer `409 plugin_delete_itemised` and change nothing.
  A rollback that clears a plugin's newer data asks for its exact count first. Resetting a
  plugin's Settings resets only the sections the plugin declares.
