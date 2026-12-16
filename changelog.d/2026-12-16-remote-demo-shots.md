### Added

- **Maktaba Remote's Google Play listing has screenshots.** Its Queue, Needs attention and
  Machines, in English and Arabic, taken on the demo library's home by the Remote's own
  screenshot test and written to the listing by `apps/play-store/render.sh`
  ([docs/google-play.md](docs/google-play.md#store-listing)).

### Fixed

- **The Remote's system health keeps a space before "(oldest …)".** The Queue's backlog line
  read "14 jobs waiting(oldest 9 min)"; it now reads "14 jobs waiting (oldest 9 min)", in
  English and Arabic.
