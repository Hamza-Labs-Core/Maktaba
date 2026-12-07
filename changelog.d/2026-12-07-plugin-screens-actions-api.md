### Added

- **The API serves built-in plugins' screens and runs their actions.** `GET /api/plugin-screens`
  lists the screens a person may open, `GET /api/plugins/{id}/screens/{screen}` serves one, and
  `POST /api/plugins/{id}/actions/{name}` runs an action after checking that the plugin is on,
  the person's role, the input and every library it touches. A CSV upload and a one-time
  download serve the actions' files. Every write adds an audit row with ids and counts only.
  Statements gain the `libraries` scope, bound by the host to the person's libraries, and the
  `inventory` scope, which the plugin API never serves. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
