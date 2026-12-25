### Added

- **Built-in plugins can declare screens, actions and data.** A first-party manifest's
  `[trusted]` table now takes `screen`, `action`, `data`, `owns`, `host_ops` and `catchup`, and
  its screens are screen@1 documents checked against
  [shared/plugins/screen.schema.json](shared/plugins/screen.schema.json). Each validator refuses
  a bad one with `manifest_bad_screen`, `manifest_bad_action` or `manifest_bad_data`, and a
  third-party manifest that uses these keys with `plugin_trusted_field`. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
