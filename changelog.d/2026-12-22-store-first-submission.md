### Added

- **Submit a plugin from the developer console.** On plugins.maktaba.tv, **Submit a version**
  sends your signed package and its source archive with a progress bar for each. The
  submission's page then shows every automated check's result and what it means, and lets you
  answer the reviewer's question. In English and Arabic.
- **`mkp source` makes the source archive the store asks for.** It packs a Rust project with
  all its dependencies, so it builds with no network, and leaves out build output and keys.

### Changed

- **The store rebuilds Rust plugins with a pinned Rust version.** The check's report names the
  version, and `mkp new rust` puts the same one in your project, so your build can match the
  store's byte for byte.

### Fixed

- **Store checks that never finish now end.** After 45 minutes the store ends them, emails you,
  and lets you submit the same version again.
- **A plugin's description shows on its store page.** It is read from the `description` string
  beside the summary's in your package.
- **A new Rust plugin that compares text builds.** `mkp new rust` no longer fails to link with a
  missing `memcmp`, and now includes `Cargo.lock`.
