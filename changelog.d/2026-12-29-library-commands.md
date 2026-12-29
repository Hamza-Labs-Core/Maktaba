### Added

- **The library from the command line and an AI app.** On the server's own machine,
  `maktaba-server videos` lists, searches and exports the videos with their timed subtitles (JSON,
  SRT, WebVTT), and `maktaba-server mcp` gives the same to an AI app such as Claude. Both only
  read, and neither needs a token. See the
  [guide](docs/developers/contributing/library-commands.md).

### Fixed

- **A long transcript is no longer cut off in the API.** `GET /api/videos/{id}/segments` now gives
  the `next` page it always documented.
- **Search stays quick on a large, busy home.** When checking the search index took too long,
  search read every transcript line as well, which could take half a minute.
