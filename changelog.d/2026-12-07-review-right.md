### Added

- **A review right: someone can correct transcripts without being an admin.** An admin turns on
  **Can review and correct transcripts** for a user in Settings → Users (shown while a plugin
  with a reviewer screen is installed). The user can then correct transcripts only in the
  libraries where their role is write or admin. `GET /api/users/{id}/rights` and
  `PUT`/`DELETE /api/users/{id}/rights/review` manage it, each change writes an audit row, and
  `GET /api/auth/me` answers the session's `rights`. A change reaches the person's open apps at
  once. A sign-in through Maktaba Cloud holds no right. See
  [docs/developers/plugins/first-party.md](docs/developers/plugins/first-party.md).
